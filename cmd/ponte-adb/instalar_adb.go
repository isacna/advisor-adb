package main

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Endereço fixo do pacote oficial do Google. Nada vindo do servidor da ponte
// muda o que é baixado.
const urlPlatformTools = "https://dl.google.com/android/repository/platform-tools-latest-windows.zip"

const (
	maxZip       = 100 << 20
	maxExtraido  = 500 << 20
	pastaPacote  = "platform-tools"
	prazoBaixar  = 10 * time.Minute
	ajudaBaixar  = "Confira a internet e abra o programa de novo, ou instale pelo Android Studio (SDK Tools > Android SDK Platform-Tools)"
	perguntaBaix = "Baixar e instalar agora o Android Platform-Tools, do site oficial do Google (cerca de 8 MB)? [S/n] "
)

// oferecerADB pergunta e instala o adb na pasta padrão do Android Studio.
// Devolve o erro original se a pessoa não quiser ou o sistema não for Windows.
func oferecerADB(naoAchei error) (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || base == "" {
		return "", naoAchei
	}
	fmt.Println("\nFalta o adb, o programa do Google que conversa com o celular ou TV box.")
	fmt.Println("Ao instalar, você aceita os termos do Android SDK: https://developer.android.com/studio/terms")
	fmt.Print(perguntaBaix)
	if !respondeuSim(os.Stdin) {
		return "", naoAchei
	}
	fmt.Println("Baixando... pode levar alguns minutos.")
	adb, err := instalarADB(filepath.Join(base, "Android", "Sdk"), urlPlatformTools)
	if err != nil {
		return "", fmt.Errorf("não consegui instalar o adb (%w). %s", err, ajudaBaixar)
	}
	fmt.Println("adb instalado.")
	return adb, nil
}

// respondeuSim aceita Enter como sim. Entrada fechada conta como não.
func respondeuSim(r io.Reader) bool {
	linha, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && linha == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(linha)) {
	case "", "s", "sim":
		return true
	}
	return false
}

// instalarADB baixa e extrai numa pasta temporária dentro do SDK e só então a
// renomeia: uma queda no meio não deixa um adb pela metade.
func instalarADB(sdk, url string) (string, error) {
	destino := filepath.Join(sdk, pastaPacote)
	if _, err := os.Stat(destino); err == nil {
		return "", fmt.Errorf("a pasta %s já existe, mas está sem o adb.exe; apague-a ou mude o nome dela", destino)
	}
	if err := os.MkdirAll(sdk, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(sdk, ".ponte-adb-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	pacote := filepath.Join(tmp, "pacote.zip")
	if err := baixar(url, pacote); err != nil {
		return "", err
	}
	if err := extrair(pacote, tmp); err != nil {
		return "", err
	}
	if st, err := os.Stat(filepath.Join(tmp, pastaPacote, "adb.exe")); err != nil || !st.Mode().IsRegular() {
		return "", errors.New("o pacote baixado não tem o adb.exe")
	}
	if err := os.Rename(filepath.Join(tmp, pastaPacote), destino); err != nil {
		return "", err
	}
	return filepath.Join(destino, "adb.exe"), nil
}

func baixar(url, arquivo string) error {
	c := http.Client{
		Timeout: prazoBaixar,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) >= 5 {
				return errors.New("redirecionamento recusado")
			}
			return nil
		},
	}
	resp, err := c.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("o site respondeu %s", resp.Status)
	}
	return gravar(arquivo, resp.Body, maxZip)
}

// extrair só aceita arquivos dentro de platform-tools/.
func extrair(pacote, pasta string) error {
	z, err := zip.OpenReader(pacote)
	if err != nil {
		return fmt.Errorf("arquivo baixado inválido: %w", err)
	}
	defer z.Close()
	resta := int64(maxExtraido)
	for _, f := range z.File {
		if !filepath.IsLocal(f.Name) || !strings.HasPrefix(f.Name, pastaPacote+"/") || strings.Contains(f.Name, `\`) {
			return errors.New("arquivo baixado inválido: caminho inesperado")
		}
		alvo := filepath.Join(pasta, filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(alvo, 0o755); err != nil {
				return err
			}
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(resta) {
			return errors.New("arquivo baixado inválido: conteúdo inesperado")
		}
		resta -= int64(f.UncompressedSize64)
		if err := os.MkdirAll(filepath.Dir(alvo), 0o755); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		err = gravar(alvo, r, int64(f.UncompressedSize64))
		_ = r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func gravar(arquivo string, r io.Reader, limite int64) error {
	w, err := os.OpenFile(arquivo, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, limite+1))
	if errFechar := w.Close(); err == nil {
		err = errFechar
	}
	if err == nil && n > limite {
		err = errors.New("arquivo maior que o esperado")
	}
	return err
}
