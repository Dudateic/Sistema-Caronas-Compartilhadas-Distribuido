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
	ReservaID  string `json:"reserva_id"`
	Passageiro string `json:"passageiro"`
	ValorTotal int64  `json:"valor_total"`
	Status     string `json:"status"` // "BLOQUEADO" ou "LIQUIDADO"
}

// Estado representa a maquina de estados deterministica derivada dos blocos confirmados.
type Estado struct {
	contas    map[string]Conta
	bloqueios map[string]BloqueioPagamento
}

func NovoEstado() *Estado {
	return &Estado{
		contas:    make(map[string]Conta),
		bloqueios: make(map[string]BloqueioPagamento),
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
	return &Estado{contas: contas, bloqueios: bloqueios}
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

// AplicarTransacao valida regras monetarias (nonce sequencial, saldo, gasto duplo,
// bloqueio e liquidacao) e atualiza o estado em memoria.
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
		if _, existe := e.bloqueios[dados.ReservaID]; existe {
			return fmt.Errorf("%w: %s", ErrBloqueioJaExiste, dados.ReservaID)
		}
		if contaRem.Saldo < tx.Valor {
			return fmt.Errorf("%w: passageiro %s tem %d, reserva exige %d",
				ErrSaldoInsuficiente, tx.Remetente, contaRem.Saldo, tx.Valor)
		}

		// Deduz do saldo disponivel do passageiro e move para o escrow da reserva
		contaRem.Saldo -= tx.Valor
		contaRem.Nonce = tx.Nonce
		e.contas[tx.Remetente] = contaRem
		e.bloqueios[dados.ReservaID] = BloqueioPagamento{
			ReservaID:  dados.ReservaID,
			Passageiro: tx.Remetente,
			ValorTotal: tx.Valor,
			Status:     "BLOQUEADO",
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

		// Libera o escrow e credita cada motorista (inclusive de empresas diferentes)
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

	default:
		return fmt.Errorf("%w: tipo desconhecido %q", ErrTransacaoInvalida, tx.Tipo)
	}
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
	return nil
}

// ReconstruirEstado recalcula saldos, nonces e bloqueios do genesis ate a ponta.
func ReconstruirEstado(blocos []*Bloco) (*Estado, error) {
	est := NovoEstado()
	for _, b := range blocos {
		if err := est.AplicarBloco(b); err != nil {
			return nil, err
		}
	}
	return est, nil
}
