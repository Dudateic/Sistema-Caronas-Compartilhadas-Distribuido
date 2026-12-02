// Package identidade implementa a identidade criptografica das entidades do
// consorcio (passageiros, motoristas e empresas): geracao de pares de chaves
// Ed25519, armazenamento, assinatura digital de mensagens e verificacao.
package identidade

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"unicode/utf8"
)

// TipoEntidade indica quem esta assinando.
type TipoEntidade string

const (
	Passageiro TipoEntidade = "passageiro"
	Motorista  TipoEntidade = "motorista"
	Empresa    TipoEntidade = "empresa"
)

func (t TipoEntidade) Valido() bool {
	return t == Passageiro || t == Motorista || t == Empresa
}

func validarIdentificacao(tipo TipoEntidade, id string) error {
	if !tipo.Valido() {
		return ErrTipoInvalido
	}
	if len(id) == 0 || len(id) > 128 || !utf8.ValidString(id) {
		return ErrIDInvalido
	}
	return nil
}

// ParDeChaves e um par Ed25519.
type ParDeChaves struct {
	Publica ed25519.PublicKey
	Privada ed25519.PrivateKey
}

// GerarParDeChaves cria um novo par usando o CSPRNG do sistema.
func GerarParDeChaves() (*ParDeChaves, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("identidade: falha ao gerar chaves: %w", err)
	}
	return &ParDeChaves{Publica: pub, Privada: priv}, nil
}

// PublicaPEM serializa a chave publica (PKIX, bloco "PUBLIC KEY").
func (p *ParDeChaves) PublicaPEM() ([]byte, error) { return PublicaParaPEM(p.Publica) }

// PrivadaPEM serializa a chave privada (PKCS#8, bloco "PRIVATE KEY").
// O resultado e sigiloso: nao registre em log nem transmita.
func (p *ParDeChaves) PrivadaPEM() ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(p.Privada)
	if err != nil {
		return nil, fmt.Errorf("identidade: falha ao serializar chave privada: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func PublicaParaPEM(pub ed25519.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, fmt.Errorf("identidade: falha ao serializar chave publica: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), nil
}

func ParsePublicaPEM(dados []byte) (ed25519.PublicKey, error) {
	bloco, _ := pem.Decode(dados)
	if bloco == nil || bloco.Type != "PUBLIC KEY" {
		return nil, ErrPEMInvalido
	}
	k, err := x509.ParsePKIXPublicKey(bloco.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPEMInvalido, err)
	}
	pub, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, ErrChaveNaoEd25519
	}
	return pub, nil
}

func ParsePrivadaPEM(dados []byte) (*ParDeChaves, error) {
	bloco, _ := pem.Decode(dados)
	if bloco == nil || bloco.Type != "PRIVATE KEY" {
		return nil, ErrPEMInvalido
	}
	k, err := x509.ParsePKCS8PrivateKey(bloco.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPEMInvalido, err)
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, ErrChaveNaoEd25519
	}
	return &ParDeChaves{Publica: priv.Public().(ed25519.PublicKey), Privada: priv}, nil
}

// Impressao devolve o fingerprint (SHA-256, hex) de uma chave publica, util
// para conferir uma chave "por fora do canal" (ex.: ao cadastrar uma empresa).
func Impressao(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:])
}
