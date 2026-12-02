package identidade

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Identidade e uma entidade do consorcio com sua chave privada em memoria.
type Identidade struct {
	Tipo     TipoEntidade
	ID       string // login do usuario ou nome da empresa (ex.: "A")
	CriadaEm time.Time
	par      *ParDeChaves
}

// IdentidadePublica e a parte compartilhavel: pode ser enviada a outros
// servidores e guardada no Diretorio.
type IdentidadePublica struct {
	Tipo         TipoEntidade `json:"tipo"`
	ID           string       `json:"id"`
	ChavePublica string       `json:"chave_publica"` // PEM
	Impressao    string       `json:"impressao"`     // SHA-256 hex da chave
	CriadaEm     time.Time    `json:"criada_em"`
	Revogada     bool         `json:"revogada,omitempty"`
}

// RegistroChave e o payload da prova de posse (ver ProvaDePosse).
type RegistroChave struct {
	Tipo         TipoEntidade `json:"tipo"`
	ID           string       `json:"id"`
	ChavePublica string       `json:"chave_publica"`
}

// NovaIdentidade gera um par de chaves novo para a entidade.
func NovaIdentidade(tipo TipoEntidade, id string) (*Identidade, error) {
	if err := validarIdentificacao(tipo, id); err != nil {
		return nil, err
	}
	par, err := GerarParDeChaves()
	if err != nil {
		return nil, err
	}
	return &Identidade{Tipo: tipo, ID: id, CriadaEm: time.Now().UTC(), par: par}, nil
}

func (i *Identidade) Impressao() string { return Impressao(i.par.Publica) }

func (i *Identidade) Publica() IdentidadePublica {
	pem, _ := PublicaParaPEM(i.par.Publica) // nao falha para Ed25519 valida
	return IdentidadePublica{
		Tipo: i.Tipo, ID: i.ID, ChavePublica: string(pem),
		Impressao: i.Impressao(), CriadaEm: i.CriadaEm,
	}
}

// Assinar serializa payload em JSON e devolve o envelope assinado.
func (i *Identidade) Assinar(payload any) (*EnvelopeAssinado, error) {
	return i.assinarEm(payload, time.Now())
}

func (i *Identidade) assinarEm(payload any, agora time.Time) (*EnvelopeAssinado, error) {
	bruto, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("identidade: payload nao serializavel: %w", err)
	}
	compacto, err := compactar(bruto)
	if err != nil {
		return nil, err
	}
	n := make([]byte, 16)
	if _, err := rand.Read(n); err != nil {
		return nil, fmt.Errorf("identidade: falha ao gerar nonce: %w", err)
	}
	env := &EnvelopeAssinado{
		Tipo: i.Tipo, Signatario: i.ID, Timestamp: agora.UnixMilli(),
		Nonce: hex.EncodeToString(n), Payload: compacto,
	}
	sig := ed25519.Sign(i.par.Privada,
		bytesAssinados(env.Tipo, env.Signatario, env.Timestamp, env.Nonce, compacto))
	env.Assinatura = base64.StdEncoding.EncodeToString(sig)
	return env, nil
}

// ProvaDePosse gera um envelope, assinado com a propria chave, declarando
// "esta e a minha chave publica". Quem registra a chave (RegistrarComProva)
// ganha a garantia de que o solicitante possui a chave privada correspondente.
func (i *Identidade) ProvaDePosse() (*EnvelopeAssinado, error) {
	pub := i.Publica()
	return i.Assinar(RegistroChave{Tipo: i.Tipo, ID: i.ID, ChavePublica: pub.ChavePublica})
}
