package blockchain

import (
	"errors"
	"testing"
)

func TestBloqueioELiquidacaoMultiEmpresas(t *testing.T) {
	bc := NovaBlockchain("A")

	// 1. Emite R$ 100,00 (10000 centavos) para a passageira ana
	em, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, bc.ProximoNonce("A"), nil)
	if _, err := bc.AdicionarBloco([]Transacao{*em}, "A", nil); err != nil {
		t.Fatal(err)
	}

	// 2. Na confirmacao da reserva, bloqueia R$ 60,00 (6000 centavos) de ana
	bloqTx, err := NovaTransacao(TxBloqueioPagamento, "ana", "escrow:res_01", 6000, bc.ProximoNonce("ana"),
		DadosBloqueioPagamento{ReservaID: "res_01"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bc.AdicionarBloco([]Transacao{*bloqTx}, "A", nil); err != nil {
		t.Fatalf("bloqueio falhou: %v", err)
	}

	// Saldo disponivel de ana cai para 4000; bloqueio fica ativo
	if bc.Saldo("ana") != 4000 {
		t.Fatalf("saldo ana esperado 4000, veio %d", bc.Saldo("ana"))
	}
	b, ok := bc.Bloqueio("res_01")
	if !ok || b.Status != "BLOQUEADO" || b.ValorTotal != 6000 {
		t.Fatalf("bloqueio inesperado: %+v ok=%v", b, ok)
	}

	// 3. Ao final da viagem, liquida e divide entre motorista_A (empresa A) e motorista_B (empresa B)
	liqTx, err := NovaTransacao(TxLiquidacaoViagem, "A", "escrow:res_01", 0, bc.ProximoNonce("A"),
		DadosLiquidacaoViagem{
			ReservaID: "res_01",
			Divisoes: []DivisaoPagamento{
				{Empresa: "A", Motorista: "motorista_A", Valor: 2500},
				{Empresa: "B", Motorista: "motorista_B", Valor: 3500},
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bc.AdicionarBloco([]Transacao{*liqTx}, "A", nil); err != nil {
		t.Fatalf("liquidacao falhou: %v", err)
	}

	// Verifica saldos finais e conservacao total (4000 + 2500 + 3500 == 10000)
	if bc.Saldo("ana") != 4000 || bc.Saldo("motorista_A") != 2500 || bc.Saldo("motorista_B") != 3500 {
		t.Fatalf("saldos finais incorretos: ana=%d motA=%d motB=%d",
			bc.Saldo("ana"), bc.Saldo("motorista_A"), bc.Saldo("motorista_B"))
	}
	b, _ = bc.Bloqueio("res_01")
	if b.Status != "LIQUIDADO" {
		t.Fatalf("esperava status LIQUIDADO, veio %s", b.Status)
	}

	// 4. Tentativa de liquidar a mesma reserva novamente deve falhar
	liqDup, _ := NovaTransacao(TxLiquidacaoViagem, "A", "escrow:res_01", 0, bc.ProximoNonce("A"),
		DadosLiquidacaoViagem{
			ReservaID: "res_01",
			Divisoes:  []DivisaoPagamento{{Empresa: "A", Motorista: "motorista_A", Valor: 6000}},
		})
	if _, err := bc.AdicionarBloco([]Transacao{*liqDup}, "A", nil); !errors.Is(err, ErrBloqueioJaLiquidado) {
		t.Fatalf("esperava ErrBloqueioJaLiquidado, veio %v", err)
	}
}

func TestLiquidacaoRejeitaDivisaoDivergente(t *testing.T) {
	bc := NovaBlockchain("A")

	em, _ := NovaTransacao(TxEmissao, "A", "ana", 5000, 1, nil)
	_, _ = bc.AdicionarBloco([]Transacao{*em}, "A", nil)

	bloqTx, _ := NovaTransacao(TxBloqueioPagamento, "ana", "escrow:res_02", 5000, 1,
		DadosBloqueioPagamento{ReservaID: "res_02"})
	_, _ = bc.AdicionarBloco([]Transacao{*bloqTx}, "A", nil)

	// Soma das divisoes (4000) != valor bloqueado (5000)
	liqInvalida, _ := NovaTransacao(TxLiquidacaoViagem, "A", "escrow:res_02", 0, 2,
		DadosLiquidacaoViagem{
			ReservaID: "res_02",
			Divisoes: []DivisaoPagamento{
				{Empresa: "A", Motorista: "motorista_A", Valor: 2000},
				{Empresa: "B", Motorista: "motorista_B", Valor: 2000},
			},
		})
	if _, err := bc.AdicionarBloco([]Transacao{*liqInvalida}, "A", nil); !errors.Is(err, ErrDivisaoInvalida) {
		t.Fatalf("esperava ErrDivisaoInvalida, veio %v", err)
	}

	// Bloqueio continua intacto e motoristas nao receberam nada
	if bc.Saldo("motorista_A") != 0 || bc.Saldo("motorista_B") != 0 {
		t.Fatalf("motoristas receberam valor de liquidacao invalida")
	}
	if b, _ := bc.Bloqueio("res_02"); b.Status != "BLOQUEADO" {
		t.Fatalf("bloqueio deveria continuar BLOQUEADO, veio %s", b.Status)
	}
}
