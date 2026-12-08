package blockchain

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// EventoAuditado representa uma transacao localizada no ledger com contexto do bloco.
type EventoAuditado struct {
	BlocoIndice  uint64        `json:"bloco_indice"`
	BlocoHash    string        `json:"bloco_hash"`
	Proponente   string        `json:"proponente"`
	TxID         string        `json:"tx_id"`
	Tipo         TipoTransacao `json:"tipo"`
	Remetente    string        `json:"remetente"`
	Destinatario string        `json:"destinatario"`
	Valor        int64         `json:"valor"`
	Nonce        uint64        `json:"nonce"`
	Timestamp    int64         `json:"timestamp"`
	Detalhes     string        `json:"detalhes,omitempty"`
}

type RelatorioItinerario struct {
	ReservaID string             `json:"reserva_id"`
	Bloqueio  *BloqueioPagamento `json:"bloqueio,omitempty"`
	Eventos   []EventoAuditado   `json:"eventos"`
}

type RelatorioSaldo struct {
	Conta   string           `json:"conta"`
	Saldo   int64            `json:"saldo"`
	Nonce   uint64           `json:"nonce"`
	Extrato []EventoAuditado `json:"extrato"`
}

type RelatorioUsuario struct {
	Usuario   string           `json:"usuario"`
	Saldo     int64            `json:"saldo"`
	Nonce     uint64           `json:"nonce"`
	Reputacao ReputacaoUsuario `json:"reputacao"`
	Eventos   []EventoAuditado `json:"eventos"`
}

// Auditor realiza consultas somente-leitura diretamente sobre uma copia do ledger.
type Auditor struct {
	bc  *Blockchain
	dir *identidade.Diretorio
}

// AbrirAuditorOffline carrega blockchain.json (e opcionalmente o diretorio de chaves),
// valida a integridade criptografica e reconstroi o estado sem depender de servidores.
func AbrirAuditorOffline(caminhoLedger, dirIdentidades string) (*Auditor, error) {
	conteudo, err := os.ReadFile(caminhoLedger)
	if err != nil {
		return nil, fmt.Errorf("falha ao ler ledger %s: %w", caminhoLedger, err)
	}

	var blocos []*Bloco
	if err := json.Unmarshal(conteudo, &blocos); err != nil {
		return nil, fmt.Errorf("ledger corrompido (JSON invalido): %w", err)
	}

	var dir *identidade.Diretorio
	if dirIdentidades != "" {
		dir, err = identidade.NovoDiretorio(dirIdentidades)
		if err != nil {
			return nil, fmt.Errorf("falha ao carregar diretorio de identidades: %w", err)
		}
	}

	bc := &Blockchain{blocos: blocos, estado: NovoEstado()}
	if err := bc.ValidarCadeia(dir); err != nil {
		return nil, fmt.Errorf("auditoria falhou na validacao da cadeia: %w", err)
	}
	est, err := ReconstruirEstado(blocos)
	if err != nil {
		return nil, fmt.Errorf("auditoria falhou ao reconstruir estado: %w", err)
	}
	bc.estado = est

	return &Auditor{bc: bc, dir: dir}, nil
}

func (a *Auditor) Resumo() map[string]any {
	ultimo := a.bc.UltimoBloco()
	hashPonta := ""
	if ultimo != nil {
		hashPonta = ultimo.Hash
	}
	return map[string]any{
		"integro":        true,
		"total_blocos":   a.bc.Tamanho(),
		"hash_ponta":     hashPonta,
		"total_contas":   len(a.bc.Saldos()),
		"total_escrows":  len(a.bc.Bloqueios()),
		"assinaturas_ok": a.dir != nil,
	}
}

// AuditarItinerario retorna todo o ciclo de vida de uma reserva/itinerario no ledger.
func (a *Auditor) AuditarItinerario(reservaID string) RelatorioItinerario {
	rel := RelatorioItinerario{
		ReservaID: reservaID,
		Eventos:   []EventoAuditado{},
	}
	if b, ok := a.bc.Bloqueio(reservaID); ok {
		copia := b
		rel.Bloqueio = &copia
	}

	for _, bloco := range a.bc.Snapshot() {
		for _, tx := range bloco.Transacoes {
			if extrairReservaID(tx) == reservaID || tx.Destinatario == "escrow:"+reservaID {
				rel.Eventos = append(rel.Eventos, montarEvento(bloco, tx))
			}
		}
	}
	return rel
}

// AuditarSaldo retorna saldo atual, nonce e extrato completo de movimentacoes da conta.
func (a *Auditor) AuditarSaldo(conta string) RelatorioSaldo {
	rel := RelatorioSaldo{
		Conta:   conta,
		Saldo:   a.bc.Saldo(conta),
		Nonce:   a.bc.Nonce(conta),
		Extrato: []EventoAuditado{},
	}

	for _, bloco := range a.bc.Snapshot() {
		for _, tx := range bloco.Transacoes {
			if afetaConta(tx, conta) {
				rel.Extrato = append(rel.Extrato, montarEvento(bloco, tx))
			}
		}
	}
	return rel
}

// AuditarUsuario consolida saldo, reputacao portavel e todas as transacoes do usuario.
func (a *Auditor) AuditarUsuario(usuario string) RelatorioUsuario {
	saldoRel := a.AuditarSaldo(usuario)
	return RelatorioUsuario{
		Usuario:   usuario,
		Saldo:     saldoRel.Saldo,
		Nonce:     saldoRel.Nonce,
		Reputacao: a.bc.Reputacao(usuario),
		Eventos:   saldoRel.Extrato,
	}
}

func extrairReservaID(tx Transacao) string {
	if len(tx.Dados) == 0 {
		return ""
	}
	var campo struct {
		ReservaID string `json:"reserva_id"`
	}
	if json.Unmarshal(tx.Dados, &campo) == nil {
		return campo.ReservaID
	}
	return ""
}

func afetaConta(tx Transacao, conta string) bool {
	if tx.Remetente == conta || tx.Destinatario == conta {
		return true
	}
	if tx.Tipo == TxLiquidacaoViagem {
		var d DadosLiquidacaoViagem
		if json.Unmarshal(tx.Dados, &d) == nil {
			for _, div := range d.Divisoes {
				if div.Motorista == conta {
					return true
				}
			}
		}
	}
	return false
}

func montarEvento(b *Bloco, tx Transacao) EventoAuditado {
	detalhes := ""
	switch tx.Tipo {
	case TxBloqueioPagamento:
		var d DadosBloqueioPagamento
		if json.Unmarshal(tx.Dados, &d) == nil {
			detalhes = fmt.Sprintf("reserva=%s retencao=%d%%", d.ReservaID, d.PercentualRetencao)
		}
	case TxLiquidacaoViagem:
		var d DadosLiquidacaoViagem
		if json.Unmarshal(tx.Dados, &d) == nil {
			partes := make([]string, 0, len(d.Divisoes))
			for _, div := range d.Divisoes {
				partes = append(partes, fmt.Sprintf("%s(%s)=%d", div.Motorista, div.Empresa, div.Valor))
			}
			detalhes = fmt.Sprintf("reserva=%s divisoes=[%s]", d.ReservaID, strings.Join(partes, ", "))
		}
	case TxCancelamento:
		var d DadosCancelamentoReserva
		if json.Unmarshal(tx.Dados, &d) == nil && d.ReservaID != "" {
			detalhes = fmt.Sprintf("reserva=%s motivo=%s", d.ReservaID, d.Motivo)
		}
	case TxReputacao:
		var d DadosReputacao
		if json.Unmarshal(tx.Dados, &d) == nil {
			detalhes = fmt.Sprintf("evento=%s empresa=%s nota=%d reserva=%s", d.Evento, d.EmpresaOrigem, d.Nota, d.ReservaID)
		}
	}

	return EventoAuditado{
		BlocoIndice:  b.Indice,
		BlocoHash:    b.Hash,
		Proponente:   b.Proponente,
		TxID:         tx.ID,
		Tipo:         tx.Tipo,
		Remetente:    tx.Remetente,
		Destinatario: tx.Destinatario,
		Valor:        tx.Valor,
		Nonce:        tx.Nonce,
		Timestamp:    tx.Timestamp,
		Detalhes:     detalhes,
	}
}
