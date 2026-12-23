package main

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func servirZip(t *testing.T, nomes ...string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		z := zip.NewWriter(w)
		for _, n := range nomes {
			f, err := z.Create(n)
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = f.Write([]byte("conteudo"))
		}
		_ = z.Close()
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestInstalarADB(t *testing.T) {
	sdk := filepath.Join(t.TempDir(), "Android", "Sdk")
	url := servirZip(t, "platform-tools/adb.exe", "platform-tools/lib64/x.dll")
	adb, err := instalarADB(sdk, url)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(adb); err != nil || string(b) != "conteudo" {
		t.Fatalf("adb = %q, %v", b, err)
	}
	if itens, _ := os.ReadDir(sdk); len(itens) != 1 {
		t.Errorf("sobrou arquivo temporário: %v", itens)
	}
	if _, err := instalarADB(sdk, url); err == nil {
		t.Error("não pode sobrescrever uma pasta existente")
	}
}

func TestInstalarADBRecusaPacoteRuim(t *testing.T) {
	for _, nome := range []string{"../fora.exe", "platform-tools/../../fora.exe", `platform-tools/..\..\fora.exe`, "outra/adb.exe", "platform-tools/nada.txt"} {
		raiz := t.TempDir()
		sdk := filepath.Join(raiz, "Sdk")
		if _, err := instalarADB(sdk, servirZip(t, nome)); err == nil {
			t.Errorf("%q: devia falhar", nome)
		}
		if itens, _ := os.ReadDir(sdk); len(itens) != 0 {
			t.Errorf("%q: sobrou %v", nome, itens)
		}
		if itens, _ := os.ReadDir(raiz); len(itens) != 1 {
			t.Errorf("%q: escreveu fora da pasta: %v", nome, itens)
		}
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := instalarADB(t.TempDir(), srv.URL); err == nil {
		t.Error("404 devia falhar")
	}
}

func TestRespondeuSim(t *testing.T) {
	for entrada, quer := range map[string]bool{"\n": true, "\r\n": true, "S\r\n": true, "sim\n": true, "n\n": false, "x\n": false, "": false} {
		if respondeuSim(strings.NewReader(entrada)) != quer {
			t.Errorf("%q: esperava %v", entrada, quer)
		}
	}
}
