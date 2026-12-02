package identidade

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Armazem guarda os pares de chaves locais em dados/<empresa>/chaves/.
// A chave privada fica em arquivo 0600, o diretorio em 0700.
type Armazem struct {
	dir string
	mu  sync.Mutex
}

func NovoArmazem(diretorioDados string) *Armazem {
	return &Armazem{dir: filepath.Join(diretorioDados, "chaves")}
}

func nomeBase(tipo TipoEntidade, id string) string {
	// base64url permite qualquer login como nome de arquivo, sem path traversal.
	return string(tipo) + "_" + base64.RawURLEncoding.EncodeToString([]byte(id))
}

func (a *Armazem) caminhos(tipo TipoEntidade, id string) (priv, pub string) {
	base := filepath.Join(a.dir, nomeBase(tipo, id))
	return base + ".key", base + ".pub"
}

// Carregar le a identidade do disco; ErrChaveNaoEncontrada se nao existir.
func (a *Armazem) Carregar(tipo TipoEntidade, id string) (*Identidade, error) {
	if err := validarIdentificacao(tipo, id); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.carregar(tipo, id)
}

func (a *Armazem) carregar(tipo TipoEntidade, id string) (*Identidade, error) {
	caminhoPriv, _ := a.caminhos(tipo, id)
	dados, err := os.ReadFile(caminhoPriv)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrChaveNaoEncontrada
	}
	if err != nil {
		return nil, err
	}
	par, err := ParsePrivadaPEM(dados)
	if err != nil {
		return nil, fmt.Errorf("chave %s corrompida: %w", caminhoPriv, err)
	}
	criada := time.Now().UTC()
	if st, err := os.Stat(caminhoPriv); err == nil {
		criada = st.ModTime().UTC()
	}
	return &Identidade{Tipo: tipo, ID: id, CriadaEm: criada, par: par}, nil
}

// CarregarOuCriar devolve a identidade existente ou gera e persiste uma nova.
// O segundo retorno indica se ela foi criada agora. Uma chave existente porem
// ilegivel gera erro: nunca e sobrescrita silenciosamente.
func (a *Armazem) CarregarOuCriar(tipo TipoEntidade, id string) (*Identidade, bool, error) {
	if err := validarIdentificacao(tipo, id); err != nil {
		return nil, false, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	ident, err := a.carregar(tipo, id)
	if err == nil {
		return ident, false, nil
	}
	if !errors.Is(err, ErrChaveNaoEncontrada) {
		return nil, false, err
	}

	ident, err = NovaIdentidade(tipo, id)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return nil, false, err
	}
	caminhoPriv, caminhoPub := a.caminhos(tipo, id)
	privPEM, err := ident.par.PrivadaPEM()
	if err != nil {
		return nil, false, err
	}
	pubPEM, err := ident.par.PublicaPEM()
	if err != nil {
		return nil, false, err
	}
	if err := escreverAtomico(caminhoPriv, privPEM, 0o600); err != nil {
		return nil, false, err
	}
	if err := escreverAtomico(caminhoPub, pubPEM, 0o644); err != nil {
		return nil, false, err
	}
	return ident, true, nil
}

// escreverAtomico grava em arquivo temporario (0600) e renomeia, de modo que
// uma queda no meio da escrita nunca deixa um arquivo pela metade.
func escreverAtomico(caminho string, dados []byte, perm os.FileMode) error {
	dir := filepath.Dir(caminho)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	nomeTmp := tmp.Name()
	limpar := func() { _ = os.Remove(nomeTmp) }

	if _, err := tmp.Write(dados); err != nil {
		tmp.Close()
		limpar()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		limpar()
		return err
	}
	if err := tmp.Close(); err != nil {
		limpar()
		return err
	}
	if err := os.Chmod(nomeTmp, perm); err != nil {
		limpar()
		return err
	}
	if err := os.Rename(nomeTmp, caminho); err != nil {
		limpar()
		return err
	}
	return nil
}
