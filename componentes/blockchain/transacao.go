package blockchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

const contextoHashTransacao = "VaiJunto/tx/v1\x00"

type TipoTransacao string

const (
	TxReserva           TipoTransacao = "reserva"
	TxCancelamento      TipoTransacao = "cancelamento"
	TxPagamento         TipoTransacao = "pagamento"
	TxEmissao           TipoTransacao = "emissao"
	TxBloqueioPagamento TipoTransacao = "bloqueio_pagamento"
	TxLiquidacaoViagem  TipoTransacao = "liquidacao_viagem"
	TxReputacao         TipoTransacao = "reputacao"
)

type TipoEventoReputacao string

const (
	EventoAvaliacao          TipoEventoReputacao = "avaliacao"
	EventoAusenciaEmbarque   TipoEventoReputacao = "ausencia_embarque"
	EventoCancelamentoTardio TipoEventoReputacao = "cancelamento_tardio"
	EventoDenuncia           TipoEventoReputacao = "denuncia"
)

// DadosReputacao e o payload das transacoes de reputacao portavel.
type DadosReputacao struct {
	Evento        TipoEventoReputacao `json:"evento"`
	ReservaID     string              `json:"reserva_id,omitempty"`
	EmpresaOrigem string              `json:"empresa_origem"` // empresa onde o evento ocorreu
	Nota          int                 `json:"nota,omitempty"` // 1 a 5 (obrigatorio para avaliacao)
	Motivo        string              `json:"motivo,omitempty"`
}

// DadosBloqueioPagamento e o payload da transacao que compromete os creditos do passageiro.
// DadosBloqueioPagamento e o payload da transacao que compromete os creditos do passageiro.
type DadosBloqueioPagamento struct {
	ReservaID            string             `json:"reserva_id"`
	PrazoCancelamento    int64              `json:"prazo_cancelamento,omitempty"`    // Unix ms limite para cancelamento sem retencao
	PercentualRetencao   int64              `json:"percentual_retencao,omitempty"`   // 0 a 100 (aplicado se cancelar apos o prazo)
	DestinatarioRetencao string             `json:"destinatario_retencao,omitempty"` // usado se Divisoes estiver vazio
	Divisoes             []DivisaoPagamento `json:"divisoes,omitempty"`              // proporcao dos motoristas para eventual retencao
	Trechos              any                `json:"trechos,omitempty"`
}

// DadosCancelamentoReserva e o payload da transacao de cancelamento de uma reserva bloqueada.
type DadosCancelamentoReserva struct {
	ReservaID string `json:"reserva_id"`
	Motivo    string `json:"motivo,omitempty"`
}

// DivisaoPagamento define a parcela de um motorista (de qualquer empresa do consorcio).
type DivisaoPagamento struct {
	Empresa   string `json:"empresa"`
	Motorista string `json:"motorista"`
	Valor     int64  `json:"valor"` // em centavos
}

// DadosLiquidacaoViagem e o payload da transacao que libera e divide o valor bloqueado.
type DadosLiquidacaoViagem struct {
	ReservaID string             `json:"reserva_id"`
	Divisoes  []DivisaoPagamento `json:"divisoes"`
}

// Transacao representa um registro imutavel confirmado na blockchain.
type Transacao struct {
	ID           string                       `json:"id"` // SHA-256 hex do conteudo canonico
	Tipo         TipoTransacao                `json:"tipo"`
	Remetente    string                       `json:"remetente"`
	Destinatario string                       `json:"destinatario"`
	Valor        int64                        `json:"valor"` // em centavos
	Nonce        uint64                       `json:"nonce"`
	Timestamp    int64                        `json:"timestamp"` // milissegundos Unix
	Dados        json.RawMessage              `json:"dados,omitempty"`
	Assinatura   *identidade.EnvelopeAssinado `json:"assinatura,omitempty"`
}

// NovaTransacao cria uma transacao com timestamp atual e ID (hash) calculado.
func NovaTransacao(tipo TipoTransacao, remetente, destinatario string, valor int64, nonce uint64, dados any) (*Transacao, error) {
	var raw json.RawMessage
	if dados != nil {
		b, err := json.Marshal(dados)
		if err != nil {
			return nil, fmt.Errorf("%w: dados nao serializaveis: %v", ErrTransacaoInvalida, err)
		}
		var compacto bytes.Buffer
		if err := json.Compact(&compacto, b); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTransacaoInvalida, err)
		}
		raw = compacto.Bytes()
	}

	tx := &Transacao{
		Tipo:         tipo,
		Remetente:    remetente,
		Destinatario: destinatario,
		Valor:        valor,
		Nonce:        nonce,
		Timestamp:    time.Now().UTC().UnixMilli(),
		Dados:        raw,
	}

	hash, err := tx.CalcularHash()
	if err != nil {
		return nil, err
	}
	tx.ID = hash
	return tx, nil
}

// Assinar assina o hash canonico da transacao com a identidade fornecida.
func (t *Transacao) Assinar(id *identidade.Identidade) error {
	if id == nil {
		return ErrAssinaturaAusente
	}
	if err := t.Validar(nil); err != nil {
		return err
	}
	env, err := id.Assinar(map[string]string{"tx_id": t.ID})
	if err != nil {
		return err
	}
	t.Assinatura = env
	return nil
}

// CalcularHash retorna o SHA-256 hex canonico da transacao.
func (t *Transacao) CalcularHash() (string, error) {
	dadosCompactos, err := compactarOpcional(t.Dados)
	if err != nil {
		return "", err
	}

	var b bytes.Buffer
	b.WriteString(contextoHashTransacao)
	escreverCampos(&b,
		[]byte(t.Tipo),
		[]byte(t.Remetente),
		[]byte(t.Destinatario),
		[]byte(strconv.FormatInt(t.Valor, 10)),
		[]byte(strconv.FormatUint(t.Nonce, 10)),
		[]byte(strconv.FormatInt(t.Timestamp, 10)),
		dadosCompactos,
	)

	sum := sha256.Sum256(b.Bytes())
	return hex.EncodeToString(sum[:]), nil
}

// Validar verifica campos obrigatorios, integridade do hash e, quando dir != nil
// e a transacao possui assinatura, valida a assinatura Ed25519 contra o diretorio.
func (t *Transacao) Validar(dir *identidade.Diretorio) error {
	if t == nil || t.Tipo == "" || t.Remetente == "" || t.Valor < 0 || t.Timestamp <= 0 {
		return ErrTransacaoInvalida
	}
	esperado, err := t.CalcularHash()
	if err != nil {
		return err
	}
	if t.ID != esperado {
		return fmt.Errorf("%w: esperado %s, encontrado %s", ErrHashTransacaoInvalido, esperado, t.ID)
	}
	if dir != nil && t.Assinatura != nil {
		if err := validarEnvelopeOffline(t.Assinatura, dir, "tx_id", t.ID); err != nil {
			return err
		}
	}
	return nil
}

func validarEnvelopeOffline(env *identidade.EnvelopeAssinado, dir *identidade.Diretorio, chave, valorEsperado string) error {
	info, ok := dir.Buscar(env.Tipo, env.Signatario)
	if !ok {
		return fmt.Errorf("%w: signatario %s/%s desconhecido", ErrAssinaturaInvalida, env.Tipo, env.Signatario)
	}
	pub, err := identidade.ParsePublicaPEM([]byte(info.ChavePublica))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAssinaturaInvalida, err)
	}
	if err := env.VerificarAssinatura(pub); err != nil {
		return fmt.Errorf("%w: %v", ErrAssinaturaInvalida, err)
	}
	var payload map[string]string
	if err := env.Decodificar(&payload); err != nil || payload[chave] != valorEsperado {
		return fmt.Errorf("%w: payload nao corresponde ao hash %s", ErrAssinaturaInvalida, valorEsperado)
	}
	return nil
}

func compactarOpcional(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		return nil, fmt.Errorf("%w: json invalido em dados", ErrTransacaoInvalida)
	}
	return out.Bytes(), nil
}

// escreverCampos prefixa cada campo com seu tamanho em uint32 big-endian,
// impedindo colisoes estruturais ("ab"+"c" != "a"+"bc").
func escreverCampos(b *bytes.Buffer, campos ...[]byte) {
	var n [4]byte
	for _, campo := range campos {
		binary.BigEndian.PutUint32(n[:], uint32(len(campo)))
		b.Write(n[:])
		b.Write(campo)
	}
}
