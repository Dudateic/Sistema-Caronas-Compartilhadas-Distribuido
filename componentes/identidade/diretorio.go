package identidade

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type entrada struct {
	info  IdentidadePublica
	chave ed25519.PublicKey
}

// Diretorio e o cadastro local de chaves publicas conhecidas por este servidor:
// os usuarios da propria empresa e as empresas parceiras. Persistido em
// dados/<empresa>/identidades.json.
type Diretorio struct {
	caminho  string // vazio = apenas em memoria
	mu       sync.RWMutex
	entradas map[string]*entrada
	agora    func() time.Time
}

func chaveDiretorio(tipo TipoEntidade, id string) string { return string(tipo) + "/" + id }

// NovoDiretorio carrega (ou cria) o diretorio em diretorioDados. Com string
// vazia funciona apenas em memoria.
func NovoDiretorio(diretorioDados string) (*Diretorio, error) {
	d := &Diretorio{entradas: map[string]*entrada{}, agora: time.Now}
	if diretorioDados == "" {
		return d, nil
	}
	d.caminho = filepath.Join(diretorioDados, "identidades.json")

	conteudo, err := os.ReadFile(d.caminho)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(conteudo) == 0) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	var salvo map[string]IdentidadePublica
	if err := json.Unmarshal(conteudo, &salvo); err != nil {
		return nil, err
	}
	for k, info := range salvo {
		pub, err := ParsePublicaPEM([]byte(info.ChavePublica))
		if err != nil {
			return nil, err
		}
		d.entradas[k] = &entrada{info: info, chave: pub}
	}
	return d, nil
}

func (d *Diretorio) salvar() error {
	if d.caminho == "" {
		return nil
	}
	mapa := make(map[string]IdentidadePublica, len(d.entradas))
	for k, e := range d.entradas {
		mapa[k] = e.info
	}
	dados, err := json.MarshalIndent(mapa, "", "  ")
	if err != nil {
		return err
	}
	return escreverAtomico(d.caminho, dados, 0o644)
}

// Registrar cadastra uma chave publica. E idempotente para a mesma chave e
// falha com ErrChaveDivergente se a identidade ja tem outra chave: isso
// impede que um impostor "troque" a chave de alguem. Use RegistrarComProva
// quando o dado vem de um cliente, e confira a Impressao quando vem de outra
// empresa.
func (d *Diretorio) Registrar(info IdentidadePublica) error {
	if err := validarIdentificacao(info.Tipo, info.ID); err != nil {
		return err
	}
	pub, err := ParsePublicaPEM([]byte(info.ChavePublica))
	if err != nil {
		return err
	}
	info.Impressao = Impressao(pub) // nunca confiar no valor recebido
	info.Revogada = false
	if info.CriadaEm.IsZero() {
		info.CriadaEm = d.agora().UTC()
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	k := chaveDiretorio(info.Tipo, info.ID)
	if existente, ok := d.entradas[k]; ok {
		if existente.info.Impressao == info.Impressao {
			return nil
		}
		return ErrChaveDivergente
	}
	d.entradas[k] = &entrada{info: info, chave: pub}
	if err := d.salvar(); err != nil {
		delete(d.entradas, k)
		return err
	}
	return nil
}

// RegistrarComProva registra a chave contida em uma prova de posse
// (Identidade.ProvaDePosse), depois de confirmar que o envelope foi assinado
// pela chave privada correspondente e esta dentro da janela de tolerancia.
func (d *Diretorio) RegistrarComProva(prova *EnvelopeAssinado, tolerancia time.Duration) error {
	if prova == nil {
		return ErrEnvelopeInvalido
	}
	var reg RegistroChave
	if err := prova.Decodificar(&reg); err != nil {
		return ErrEnvelopeInvalido
	}
	if reg.Tipo != prova.Tipo || reg.ID != prova.Signatario {
		return ErrSignatarioInesperado
	}
	pub, err := ParsePublicaPEM([]byte(reg.ChavePublica))
	if err != nil {
		return err
	}
	if err := verificarAssinatura(prova, pub); err != nil {
		return err
	}
	if !dentroDaJanela(d.agora(), prova.Timestamp, tolerancia) {
		return ErrTimestampForaDaJanela
	}
	return d.Registrar(IdentidadePublica{Tipo: reg.Tipo, ID: reg.ID, ChavePublica: reg.ChavePublica})
}

// Revogar invalida a identidade: assinaturas futuras passam a ser recusadas.
func (d *Diretorio) Revogar(tipo TipoEntidade, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.entradas[chaveDiretorio(tipo, id)]
	if !ok {
		return ErrSignatarioDesconhecido
	}
	e.info.Revogada = true
	return d.salvar()
}

func (d *Diretorio) Buscar(tipo TipoEntidade, id string) (IdentidadePublica, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	e, ok := d.entradas[chaveDiretorio(tipo, id)]
	if !ok {
		return IdentidadePublica{}, false
	}
	return e.info, true
}

func (d *Diretorio) chave(tipo TipoEntidade, id string) (ed25519.PublicKey, bool, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	e, ok := d.entradas[chaveDiretorio(tipo, id)]
	if !ok {
		return nil, false, ErrSignatarioDesconhecido
	}
	return e.chave, e.info.Revogada, nil
}

func dentroDaJanela(agora time.Time, tsMillis int64, tolerancia time.Duration) bool {
	diff := agora.Sub(time.UnixMilli(tsMillis))
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerancia
}
