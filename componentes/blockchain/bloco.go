package blockchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

const contextoHashBloco = "VaiJunto/bloco/v1\x00"

// HashGenesisAnterior e o hash anterior convencionado para o bloco 0 (64 zeros).
var HashGenesisAnterior = strings.Repeat("0", 64)

// Bloco agrupa transacoes e encadeia criptograficamente com o bloco anterior.
type Bloco struct {
	Indice         uint64                       `json:"indice"`
	Timestamp      int64                        `json:"timestamp"`
	HashAnterior   string                       `json:"hash_anterior"`
	Transacoes     []Transacao                  `json:"transacoes"`
	RaizTransacoes string                       `json:"raiz_transacoes"` // Merkle root
	Nonce          uint64                       `json:"nonce"`
	Proponente     string                       `json:"proponente"`
	Hash           string                       `json:"hash"`
	Assinatura     *identidade.EnvelopeAssinado `json:"assinatura,omitempty"`
}

// NovoBlocoGenesis cria o bloco 0 da cadeia.
func NovoBlocoGenesis(proponente string) *Bloco {
	b := &Bloco{
		Indice:       0,
		Timestamp:    time.Now().UTC().UnixMilli(),
		HashAnterior: HashGenesisAnterior,
		Transacoes:   []Transacao{},
		Proponente:   proponente,
	}
	b.RaizTransacoes = CalcularRaizTransacoes(b.Transacoes)
	b.Hash = b.CalcularHash()
	return b
}

// NovoBloco cria um novo bloco encadeado a partir do bloco anterior.
func NovoBloco(anterior *Bloco, transacoes []Transacao, proponente string) (*Bloco, error) {
	if anterior == nil {
		return nil, ErrGenesisInvalido
	}

	copiaTxs := make([]Transacao, len(transacoes))
	for i := range transacoes {
		if err := transacoes[i].Validar(nil); err != nil {
			return nil, fmt.Errorf("transacao %d invalida: %w", i, err)
		}
		copiaTxs[i] = transacoes[i]
	}

	b := &Bloco{
		Indice:       anterior.Indice + 1,
		Timestamp:    time.Now().UTC().UnixMilli(),
		HashAnterior: anterior.Hash,
		Transacoes:   copiaTxs,
		Proponente:   proponente,
	}
	b.RaizTransacoes = CalcularRaizTransacoes(b.Transacoes)
	b.Hash = b.CalcularHash()
	return b, nil
}

// Assinar assina o hash do bloco com a identidade da empresa proponente.
func (b *Bloco) Assinar(id *identidade.Identidade) error {
	if id == nil {
		return ErrAssinaturaAusente
	}
	env, err := id.Assinar(map[string]string{"bloco_hash": b.Hash})
	if err != nil {
		return err
	}
	b.Assinatura = env
	return nil
}

// CalcularHash calcula o SHA-256 do cabecalho do bloco.
func (b *Bloco) CalcularHash() string {
	var buf bytes.Buffer
	buf.WriteString(contextoHashBloco)
	escreverCampos(&buf,
		[]byte(strconv.FormatUint(b.Indice, 10)),
		[]byte(strconv.FormatInt(b.Timestamp, 10)),
		[]byte(b.HashAnterior),
		[]byte(b.RaizTransacoes),
		[]byte(strconv.FormatUint(b.Nonce, 10)),
		[]byte(b.Proponente),
	)
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

// CalcularRaizTransacoes calcula a raiz Merkle (SHA-256) sobre os hashes das transacoes.
func CalcularRaizTransacoes(txs []Transacao) string {
	if len(txs) == 0 {
		vazio := sha256.Sum256(nil)
		return hex.EncodeToString(vazio[:])
	}

	nivel := make([][32]byte, len(txs))
	for i, tx := range txs {
		nivel[i] = sha256.Sum256([]byte(tx.ID))
	}

	for len(nivel) > 1 {
		if len(nivel)%2 == 1 {
			nivel = append(nivel, nivel[len(nivel)-1])
		}
		proximo := make([][32]byte, 0, len(nivel)/2)
		for i := 0; i < len(nivel); i += 2 {
			var par [64]byte
			copy(par[:32], nivel[i][:])
			copy(par[32:], nivel[i+1][:])
			proximo = append(proximo, sha256.Sum256(par[:]))
		}
		nivel = proximo
	}

	return hex.EncodeToString(nivel[0][:])
}

// Validar confere integridade interna, encadeamento e (se dir != nil) assinaturas.
func (b *Bloco) Validar(anterior *Bloco, dir *identidade.Diretorio) error {
	if b == nil {
		return ErrGenesisInvalido
	}

	if anterior == nil {
		if b.Indice != 0 || b.HashAnterior != HashGenesisAnterior {
			return fmt.Errorf("%w: indice=%d hash_anterior=%s", ErrGenesisInvalido, b.Indice, b.HashAnterior)
		}
	} else {
		if b.Indice != anterior.Indice+1 {
			return fmt.Errorf("%w: bloco %d apos %d", ErrIndiceInvalido, b.Indice, anterior.Indice)
		}
		if b.HashAnterior != anterior.Hash {
			return fmt.Errorf("%w: bloco %d aponta para %s, mas anterior tem %s",
				ErrHashAnteriorInvalido, b.Indice, b.HashAnterior, anterior.Hash)
		}
	}

	for i := range b.Transacoes {
		if err := b.Transacoes[i].Validar(dir); err != nil {
			return fmt.Errorf("bloco %d, transacao %d: %w", b.Indice, i, err)
		}
	}

	raizEsperada := CalcularRaizTransacoes(b.Transacoes)
	if b.RaizTransacoes != raizEsperada {
		return fmt.Errorf("%w: bloco %d esperado %s, encontrado %s",
			ErrRaizTransacoesInvalida, b.Indice, raizEsperada, b.RaizTransacoes)
	}

	hashEsperado := b.CalcularHash()
	if b.Hash != hashEsperado {
		return fmt.Errorf("%w: bloco %d esperado %s, encontrado %s",
			ErrHashBlocoInvalido, b.Indice, hashEsperado, b.Hash)
	}

	if dir != nil && b.Assinatura != nil {
		if b.Assinatura.Tipo != identidade.Empresa || b.Assinatura.Signatario != b.Proponente {
			return fmt.Errorf("%w: bloco %d assinado por %s/%s, esperado empresa/%s",
				ErrAssinaturaInvalida, b.Indice, b.Assinatura.Tipo, b.Assinatura.Signatario, b.Proponente)
		}
		if err := validarEnvelopeOffline(b.Assinatura, dir, "bloco_hash", b.Hash); err != nil {
			return fmt.Errorf("bloco %d: %w", b.Indice, err)
		}
	}

	return nil
}

// NovoBlocoGenesisConsorcio gera um bloco genesis deterministico identico em
// todos os nos da rede permissionada (mesmo hash em qualquer servidor).
func NovoBlocoGenesisConsorcio() *Bloco {
	b := &Bloco{
		Indice:       0,
		Timestamp:    0,
		HashAnterior: HashGenesisAnterior,
		Transacoes:   []Transacao{},
		Proponente:   "CONSORCIO",
	}
	b.RaizTransacoes = CalcularRaizTransacoes(b.Transacoes)
	b.Hash = b.CalcularHash()
	return b
}
