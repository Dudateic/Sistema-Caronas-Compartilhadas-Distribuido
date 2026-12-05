package blockchain

import (
	"errors"
	"testing"
	"time"
)

func TestCancelamentoDentroDoPrazoDevolveTotal(t *testing.T) {
	bc := NovaBlockchain("A")

	em, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, bc.ProximoNonce("A"), nil)
	_, _ = bc.AdicionarBloco([]Transacao{*em}, "A", nil)

	prazoFuturo := time.Now().UTC().Add(1 * time.Hour).UnixMilli()
	bloq, _ := NovaTransacao(TxBloqueioPagamento, "ana", "escrow:res_prazo", 6000, bc.ProximoNonce("ana"),
		DadosBloqueioPagamento{
			ReservaID:          "res_prazo",
			PrazoCancelamento:  prazoFuturo,
			PercentualRetencao: 20,
			Divisoes: []DivisaoPagamento{
				{Empresa: "A", Motorista: "mot_A", Valor: 3000},
				{Empresa: "B", Motorista: "mot_B", Valor: 3000},
			},
		})
	if _, err := bc.AdicionarBloco([]Transacao{*bloq}, "A", nil); err != nil {
		t.Fatal(err)
	}

	// Cancela antes do prazo -> devolucao integral (6000) e retencao 0
	canc, _ := NovaTransacao(TxCancelamento, "ana", "A", 0, bc.ProximoNonce("ana"),
		DadosCancelamentoReserva{ReservaID: "res_prazo", Motivo: "imprevisto"})
	if _, err := bc.AdicionarBloco([]Transacao{*canc}, "A", nil); err != nil {
		t.Fatalf("cancelamento dentro do prazo falhou: %v", err)
	}

	if bc.Saldo("ana") != 10000 || bc.Saldo("mot_A") != 0 || bc.Saldo("mot_B") != 0 {
		t.Fatalf("saldos incorretos: ana=%d mot_A=%d mot_B=%d", bc.Saldo("ana"), bc.Saldo("mot_A"), bc.Saldo("mot_B"))
	}
	b, _ := bc.Bloqueio("res_prazo")
	if b.Status != "CANCELADO" || !b.DentroDoPrazo || b.ValorDevolvido != 6000 || b.ValorRetido != 0 {
		t.Fatalf("estado do bloqueio inesperado: %+v", b)
	}
}

func TestCancelamentoForaDoPrazoAplicaRetencaoEDivideEntreMotoristas(t *testing.T) {
	bc := NovaBlockchain("A")

	em, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, bc.ProximoNonce("A"), nil)
	_, _ = bc.AdicionarBloco([]Transacao{*em}, "A", nil)

	prazoVencido := time.Now().UTC().Add(-10 * time.Minute).UnixMilli()
	bloq, _ := NovaTransacao(TxBloqueioPagamento, "ana", "escrow:res_atrasada", 6000, bc.ProximoNonce("ana"),
		DadosBloqueioPagamento{
			ReservaID:          "res_atrasada",
			PrazoCancelamento:  prazoVencido,
			PercentualRetencao: 20, // 20% de 6000 = 1200 retidos; 4800 devolvidos
			Divisoes: []DivisaoPagamento{
				{Empresa: "A", Motorista: "mot_A", Valor: 2000}, // 1/3 -> 400
				{Empresa: "B", Motorista: "mot_B", Valor: 4000}, // 2/3 -> 800
			},
		})
	if _, err := bc.AdicionarBloco([]Transacao{*bloq}, "A", nil); err != nil {
		t.Fatal(err)
	}

	// Cancela apos o prazo -> devolve 4800 para ana, retem 1200 (400 mot_A + 800 mot_B)
	canc, _ := NovaTransacao(TxCancelamento, "ana", "A", 0, bc.ProximoNonce("ana"),
		DadosCancelamentoReserva{ReservaID: "res_atrasada"})
	if _, err := bc.AdicionarBloco([]Transacao{*canc}, "A", nil); err != nil {
		t.Fatalf("cancelamento fora do prazo falhou: %v", err)
	}

	// Ana tinha 4000 livres + 4800 devolvidos = 8800; 8800 + 400 + 800 == 10000
	if bc.Saldo("ana") != 8800 || bc.Saldo("mot_A") != 400 || bc.Saldo("mot_B") != 800 {
		t.Fatalf("saldos incorretos: ana=%d mot_A=%d mot_B=%d", bc.Saldo("ana"), bc.Saldo("mot_A"), bc.Saldo("mot_B"))
	}
	b, _ := bc.Bloqueio("res_atrasada")
	if b.Status != "CANCELADO" || b.DentroDoPrazo || b.ValorDevolvido != 4800 || b.ValorRetido != 1200 {
		t.Fatalf("estado do bloqueio inesperado: %+v", b)
	}

	// Cancelamento duplicado deve falhar
	cancDup, _ := NovaTransacao(TxCancelamento, "ana", "A", 0, bc.ProximoNonce("ana"),
		DadosCancelamentoReserva{ReservaID: "res_atrasada"})
	if _, err := bc.AdicionarBloco([]Transacao{*cancDup}, "A", nil); !errors.Is(err, ErrBloqueioJaCancelado) {
		t.Fatalf("esperava ErrBloqueioJaCancelado, veio %v", err)
	}
}
