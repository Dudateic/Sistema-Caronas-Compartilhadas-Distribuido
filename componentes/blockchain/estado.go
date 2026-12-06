package blockchain

import (
	"encoding/json"
	"fmt"
)

// Conta armazena o saldo (em centavos) e o ultimo nonce confirmado de uma entidade.
type Conta struct {
	Saldo int64  `json:"saldo"`
	Nonce uint64 `json:"nonce"`
}

// BloqueioPagamento representa creditos de um passageiro retidos em escrow para uma reserva.
type BloqueioPagamento struct {
	ReservaID            string             `json:"reserva_id"`
	Passageiro           string             `json:"passageiro"`
	ValorTotal           int64              `json:"valor_total"`
	PrazoCancelamento    int64              `json:"prazo_cancelamento,omitempty"`
	PercentualRetencao   int64              `json:"percentual_retencao,omitempty"`
	DestinatarioRetencao string             `json:"destinatario_retencao,omitempty"`
	Divisoes             []DivisaoPagamento `json:"divisoes,omitempty"`
	Status               string             `json:"status"` // "BLOQUEADO", "LIQUIDADO" ou "CANCELADO"
	DentroDoPrazo        bool               `json:"dentro_do_prazo,omitempty"`
	ValorDevolvido       int64              `json:"valor_devolvido,omitempty"`
	ValorRetido          int64              `json:"valor_retido,omitempty"`
}

// RegistroReputacao representa um evento imutavel vinculado a identidade de um usuario.
type RegistroReputacao struct {
	Evento        TipoEventoReputacao `json:"evento"`
	ReservaID     string              `json:"reserva_id,omitempty"`
	EmpresaOrigem string              `json:"empresa_origem"`
	Autor         string              `json:"autor"`
	Nota          int                 `json:"nota,omitempty"`
	Motivo        string              `json:"motivo,omitempty"`
	Timestamp     int64               `json:"timestamp"`
}

// ReputacaoUsuario agrega o historico portavel de um usuario em todo o consorcio.
type ReputacaoUsuario struct {
	Usuario              string              `json:"usuario"`
	TotalAvaliacoes      int                 `json:"total_avaliacoes"`
	SomaNotas            int                 `json:"soma_notas"`
	MediaNotas           float64             `json:"media_notas"`
	AusenciasEmbarque    int                 `json:"ausencias_embarque"`
	CancelamentosTardios int                 `json:"cancelamentos_tardios"`
	Denuncias            int                 `json:"denuncias"`
	Historico            []RegistroReputacao `json:"historico"`
}

// Estado representa a maquina de estados deterministica derivada dos blocos confirmados.
type Estado struct {
	contas     map[string]Conta
	bloqueios  map[string]BloqueioPagamento
	reputacoes map[string]ReputacaoUsuario
	eventosRep map[string]bool // deduplicacao por reserva+evento+autor+alvo
}

func NovoEstado() *Estado {
	return &Estado{
		contas:     make(map[string]Conta),
		bloqueios:  make(map[string]BloqueioPagamento),
		reputacoes: make(map[string]ReputacaoUsuario),
		eventosRep: make(map[string]bool),
	}
}

// Clonar cria uma copia isolada do estado para simulacao atomica de blocos.
func (e *Estado) Clonar() *Estado {
	contas := make(map[string]Conta, len(e.contas))
	for k, v := range e.contas {
		contas[k] = v
	}
	bloqueios := make(map[string]BloqueioPagamento, len(e.bloqueios))
	for k, v := range e.bloqueios {
		bloqueios[k] = v
	}
	reputacoes := make(map[string]ReputacaoUsuario, len(e.reputacoes))
	for k, v := range e.reputacoes {
		hist := make([]RegistroReputacao, len(v.Historico))
		copy(hist, v.Historico)
		v.Historico = hist
		reputacoes[k] = v
	}
	eventosRep := make(map[string]bool, len(e.eventosRep))
	for k, v := range e.eventosRep {
		eventosRep[k] = v
	}
	return &Estado{
		contas:     contas,
		bloqueios:  bloqueios,
		reputacoes: reputacoes,
		eventosRep: eventosRep,
	}
}

func (e *Estado) Saldo(endereco string) int64 {
	return e.contas[endereco].Saldo
}

func (e *Estado) Nonce(endereco string) uint64 {
	return e.contas[endereco].Nonce
}

func (e *Estado) ProximoNonce(endereco string) uint64 {
	return e.contas[endereco].Nonce + 1
}

func (e *Estado) Bloqueio(reservaID string) (BloqueioPagamento, bool) {
	b, ok := e.bloqueios[reservaID]
	return b, ok
}

func (e *Estado) Reputacao(usuario string) ReputacaoUsuario {
	rep, ok := e.reputacoes[usuario]
	if !ok {
		return ReputacaoUsuario{Usuario: usuario, Historico: []RegistroReputacao{}}
	}
	hist := make([]RegistroReputacao, len(rep.Historico))
	copy(hist, rep.Historico)
	rep.Historico = hist
	return rep
}

func (e *Estado) Snapshot() map[string]Conta {
	copia := make(map[string]Conta, len(e.contas))
	for k, v := range e.contas {
		copia[k] = v
	}
	return copia
}

func (e *Estado) SnapshotBloqueios() map[string]BloqueioPagamento {
	copia := make(map[string]BloqueioPagamento, len(e.bloqueios))
	for k, v := range e.bloqueios {
		copia[k] = v
	}
	return copia
}

func (e *Estado) SnapshotReputacoes() map[string]ReputacaoUsuario {
	copia := make(map[string]ReputacaoUsuario, len(e.reputacoes))
	for k := range e.reputacoes {
		copia[k] = e.Reputacao(k)
	}
	return copia
}

func (e *Estado) registrarReputacao(usuario string, reg RegistroReputacao) {
	rep, ok := e.reputacoes[usuario]
	if !ok {
		rep = ReputacaoUsuario{Usuario: usuario}
	}
	switch reg.Evento {
	case EventoAvaliacao:
		rep.TotalAvaliacoes++
		rep.SomaNotas += reg.Nota
		rep.MediaNotas = float64(rep.SomaNotas) / float64(rep.TotalAvaliacoes)
	case EventoAusenciaEmbarque:
		rep.AusenciasEmbarque++
	case EventoCancelamentoTardio:
		rep.CancelamentosTardios++
	case EventoDenuncia:
		rep.Denuncias++
	}
	rep.Historico = append(rep.Historico, reg)
	e.reputacoes[usuario] = rep
}

// AplicarTransacao valida regras monetarias, de cancelamento e de reputacao
// e atualiza o estado em memoria.
func (e *Estado) AplicarTransacao(tx *Transacao) error {
	if tx == nil {
		return ErrTransacaoInvalida
	}

	contaRem := e.contas[tx.Remetente]
	esperado := contaRem.Nonce + 1
	if tx.Nonce <= contaRem.Nonce {
		return fmt.Errorf("%w: conta %s ja confirmou nonce %d (recebido %d)",
			ErrGastoDuplo, tx.Remetente, contaRem.Nonce, tx.Nonce)
	}
	if tx.Nonce != esperado {
		return fmt.Errorf("%w: conta %s esperava nonce %d, recebeu %d",
			ErrNonceInvalido, tx.Remetente, esperado, tx.Nonce)
	}

	switch tx.Tipo {
	case TxEmissao:
		if tx.Valor <= 0 {
			return ErrValorInvalido
		}
		if tx.Destinatario == "" {
			return ErrDestinatarioInvalido
		}
		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem

		contaDest := e.contas[tx.Destinatario]
		contaDest.Saldo += tx.Valor
		e.contas[tx.Destinatario] = contaDest
		return nil

	case TxPagamento, TxReserva:
		if tx.Valor <= 0 {
			return ErrValorInvalido
		}
		if tx.Destinatario == "" || tx.Destinatario == tx.Remetente {
			return ErrDestinatarioInvalido
		}
		if contaRem.Saldo < tx.Valor {
			return fmt.Errorf("%w: conta %s tem %d, tentou gastar %d",
				ErrSaldoInsuficiente, tx.Remetente, contaRem.Saldo, tx.Valor)
		}

		contaRem.Saldo -= tx.Valor
		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem

		contaDest := e.contas[tx.Destinatario]
		contaDest.Saldo += tx.Valor
		e.contas[tx.Destinatario] = contaDest
		return nil

	case TxBloqueioPagamento:
		if tx.Valor <= 0 {
			return ErrValorInvalido
		}
		var dados DadosBloqueioPagamento
		if err := json.Unmarshal(tx.Dados, &dados); err != nil || dados.ReservaID == "" {
			return ErrReservaInvalida
		}
		if dados.PercentualRetencao < 0 || dados.PercentualRetencao > 100 {
			return ErrPercentualInvalido
		}
		if _, existe := e.bloqueios[dados.ReservaID]; existe {
			return fmt.Errorf("%w: %s", ErrBloqueioJaExiste, dados.ReservaID)
		}
		if contaRem.Saldo < tx.Valor {
			return fmt.Errorf("%w: passageiro %s tem %d, reserva exige %d",
				ErrSaldoInsuficiente, tx.Remetente, contaRem.Saldo, tx.Valor)
		}

		contaRem.Saldo -= tx.Valor
		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem
		e.bloqueios[dados.ReservaID] = BloqueioPagamento{
			ReservaID:            dados.ReservaID,
			Passageiro:           tx.Remetente,
			ValorTotal:           tx.Valor,
			PrazoCancelamento:    dados.PrazoCancelamento,
			PercentualRetencao:   dados.PercentualRetencao,
			DestinatarioRetencao: dados.DestinatarioRetencao,
			Divisoes:             dados.Divisoes,
			Status:               "BLOQUEADO",
		}
		return nil

	case TxLiquidacaoViagem:
		var dados DadosLiquidacaoViagem
		if err := json.Unmarshal(tx.Dados, &dados); err != nil || dados.ReservaID == "" {
			return ErrReservaInvalida
		}
		bloq, ok := e.bloqueios[dados.ReservaID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrBloqueioNaoEncontrado, dados.ReservaID)
		}
		if bloq.Status != "BLOQUEADO" {
			return fmt.Errorf("%w: %s", ErrBloqueioJaLiquidado, dados.ReservaID)
		}
		if len(dados.Divisoes) == 0 {
			return ErrDivisaoInvalida
		}

		var soma int64
		for _, d := range dados.Divisoes {
			if d.Motorista == "" || d.Valor <= 0 {
				return ErrDivisaoInvalida
			}
			soma += d.Valor
		}
		if soma != bloq.ValorTotal {
			return fmt.Errorf("%w: soma das divisoes (%d) != valor bloqueado (%d)",
				ErrDivisaoInvalida, soma, bloq.ValorTotal)
		}

		for _, d := range dados.Divisoes {
			contaMot := e.contas[d.Motorista]
			contaMot.Saldo += d.Valor
			e.contas[d.Motorista] = contaMot
		}
		bloq.Status = "LIQUIDADO"
		e.bloqueios[dados.ReservaID] = bloq

		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem
		return nil

	case TxCancelamento:
		var dados DadosCancelamentoReserva
		if len(tx.Dados) > 0 && json.Unmarshal(tx.Dados, &dados) == nil && dados.ReservaID != "" {
			bloq, ok := e.bloqueios[dados.ReservaID]
			if !ok {
				return fmt.Errorf("%w: %s", ErrBloqueioNaoEncontrado, dados.ReservaID)
			}
			if bloq.Status == "LIQUIDADO" {
				return fmt.Errorf("%w: %s", ErrBloqueioJaLiquidado, dados.ReservaID)
			}
			if bloq.Status == "CANCELADO" {
				return fmt.Errorf("%w: %s", ErrBloqueioJaCancelado, dados.ReservaID)
			}

			dentroDoPrazo := bloq.PrazoCancelamento == 0 || tx.Timestamp <= bloq.PrazoCancelamento
			var retido int64
			if !dentroDoPrazo && bloq.PercentualRetencao > 0 {
				retido = (bloq.ValorTotal * bloq.PercentualRetencao) / 100
			}
			devolvido := bloq.ValorTotal - retido

			if devolvido > 0 {
				contaPass := e.contas[bloq.Passageiro]
				contaPass.Saldo += devolvido
				e.contas[bloq.Passageiro] = contaPass
			}
			if retido > 0 {
				if err := e.distribuirRetencao(bloq, tx.Destinatario, retido); err != nil {
					return err
				}
			}

			bloq.Status = "CANCELADO"
			bloq.DentroDoPrazo = dentroDoPrazo
			bloq.ValorDevolvido = devolvido
			bloq.ValorRetido = retido
			e.bloqueios[dados.ReservaID] = bloq

			if !dentroDoPrazo {
				e.registrarReputacao(bloq.Passageiro, RegistroReputacao{
					Evento:        EventoCancelamentoTardio,
					ReservaID:     dados.ReservaID,
					EmpresaOrigem: tx.Destinatario,
					Autor:         tx.Remetente,
					Motivo:        dados.Motivo,
					Timestamp:     tx.Timestamp,
				})
			}

			contaRem = e.contas[tx.Remetente]
			contaRem.Nonce = tx.Nonce
			e.contas[tx.Remetente] = contaRem
			return nil
		}

		if tx.Valor > 0 {
			if tx.Destinatario == "" || tx.Destinatario == tx.Remetente {
				return ErrDestinatarioInvalido
			}
			if contaRem.Saldo < tx.Valor {
				return fmt.Errorf("%w: conta %s tem %d para estorno de %d",
					ErrSaldoInsuficiente, tx.Remetente, contaRem.Saldo, tx.Valor)
			}
			contaRem.Saldo -= tx.Valor
			contaDest := e.contas[tx.Destinatario]
			contaDest.Saldo += tx.Valor
			e.contas[tx.Destinatario] = contaDest
		}
		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem
		return nil

	case TxReputacao:
		if tx.Destinatario == "" {
			return ErrDestinatarioInvalido
		}
		if tx.Destinatario == tx.Remetente {
			return ErrAutoAvaliacao
		}
		var dados DadosReputacao
		if err := json.Unmarshal(tx.Dados, &dados); err != nil {
			return ErrReputacaoInvalida
		}
		switch dados.Evento {
		case EventoAvaliacao:
			if dados.Nota < 1 || dados.Nota > 5 {
				return ErrNotaInvalida
			}
		case EventoAusenciaEmbarque, EventoCancelamentoTardio, EventoDenuncia:
		default:
			return ErrReputacaoInvalida
		}

		if dados.ReservaID != "" {
			chaveDedup := fmt.Sprintf("%s|%s|%s|%s", dados.ReservaID, dados.Evento, tx.Remetente, tx.Destinatario)
			if e.eventosRep[chaveDedup] {
				return ErrEventoReputacaoDuplicado
			}
			e.eventosRep[chaveDedup] = true
		}

		e.registrarReputacao(tx.Destinatario, RegistroReputacao{
			Evento:        dados.Evento,
			ReservaID:     dados.ReservaID,
			EmpresaOrigem: dados.EmpresaOrigem,
			Autor:         tx.Remetente,
			Nota:          dados.Nota,
			Motivo:        dados.Motivo,
			Timestamp:     tx.Timestamp,
		})

		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem
		return nil

	default:
		return fmt.Errorf("%w: tipo desconhecido %q", ErrTransacaoInvalida, tx.Tipo)
	}
}

func (e *Estado) distribuirRetencao(bloq BloqueioPagamento, fallbackDest string, retido int64) error {
	if len(bloq.Divisoes) > 0 {
		var baseTotal int64
		for _, d := range bloq.Divisoes {
			if d.Motorista == "" || d.Valor <= 0 {
				return ErrDivisaoInvalida
			}
			baseTotal += d.Valor
		}
		var distribuido int64
		for i, d := range bloq.Divisoes {
			parte := (retido * d.Valor) / baseTotal
			if i == len(bloq.Divisoes)-1 {
				parte = retido - distribuido
			}
			contaMot := e.contas[d.Motorista]
			contaMot.Saldo += parte
			e.contas[d.Motorista] = contaMot
			distribuido += parte
		}
		return nil
	}

	dest := bloq.DestinatarioRetencao
	if dest == "" {
		dest = fallbackDest
	}
	if dest == "" {
		return ErrDestinatarioInvalido
	}
	contaDest := e.contas[dest]
	contaDest.Saldo += retido
	e.contas[dest] = contaDest
	return nil
}

// AplicarBloco aplica todas as transacoes do bloco de forma atomica.
func (e *Estado) AplicarBloco(b *Bloco) error {
	if b == nil {
		return ErrGenesisInvalido
	}
	simulado := e.Clonar()
	for i := range b.Transacoes {
		if err := simulado.AplicarTransacao(&b.Transacoes[i]); err != nil {
			return fmt.Errorf("bloco %d, transacao %d: %w", b.Indice, i, err)
		}
	}
	e.contas = simulado.contas
	e.bloqueios = simulado.bloqueios
	e.reputacoes = simulado.reputacoes
	e.eventosRep = simulado.eventosRep
	return nil
}

// ReconstruirEstado recalcula saldos, nonces, bloqueios e reputacoes do genesis ate a ponta.
func ReconstruirEstado(blocos []*Bloco) (*Estado, error) {
	est := NovoEstado()
	for _, b := range blocos {
		if err := est.AplicarBloco(b); err != nil {
			return nil, err
		}
	}
	return est, nil
}
