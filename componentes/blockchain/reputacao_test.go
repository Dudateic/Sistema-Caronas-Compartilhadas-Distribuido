package blockchain

import (
	"errors"
	"testing"
	"time"
)

func TestReputacaoPortavelEntreEmpresas(t *testing.T) {
	bc := NovaBlockchain("A")

	// 1. Avaliacao de 5 estrelas registrada pela Empresa A
	av1, _ := NovaTransacao(TxReputacao, "mot_A", "ana", 0, bc.ProximoNonce("mot_A"), DadosReputacao{
		Evento:        EventoAvaliacao,
		ReservaID:     "res_1",
		EmpresaOrigem: "A",
		Nota:          5,
		Motivo:        "pontual",
	})
	if _, err := bc.AdicionarBloco([]Transacao{*av1}, "A", nil); err != nil {
		t.Fatal(err)
	}

	// 2. Ana muda para a Empresa B: recebe avaliacao 3, uma ausencia e uma denuncia
	av2, _ := NovaTransacao(TxReputacao, "mot_B", "ana", 0, bc.ProximoNonce("mot_B"), DadosReputacao{
		Evento:        EventoAvaliacao,
		ReservaID:     "res_2",
		EmpresaOrigem: "B",
		Nota:          3,
	})
	aus, _ := NovaTransacao(TxReputacao, "mot_B", "ana", 0, 2, DadosReputacao{
		Evento:        EventoAusenciaEmbarque,
		ReservaID:     "res_3",
		EmpresaOrigem: "B",
		Motivo:        "nao compareceu ao ponto",
	})
	den, _ := NovaTransacao(TxReputacao, "mot_B", "ana", 0, 3, DadosReputacao{
		Evento:        EventoDenuncia,
		ReservaID:     "res_3",
		EmpresaOrigem: "B",
		Motivo:        "comportamento inadequado",
	})
	if _, err := bc.AdicionarBloco([]Transacao{*av2, *aus, *den}, "B", nil); err != nil {
		t.Fatal(err)
	}

	// 3. Na Empresa C, Ana faz cancelamento tardio -> registrado automaticamente na reputacao
	em, _ := NovaTransacao(TxEmissao, "C", "ana", 5000, bc.ProximoNonce("C"), nil)
	_, _ = bc.AdicionarBloco([]Transacao{*em}, "C", nil)

	bloq, _ := NovaTransacao(TxBloqueioPagamento, "ana", "escrow:res_4", 2000, bc.ProximoNonce("ana"), DadosBloqueioPagamento{
		ReservaID:            "res_4",
		PrazoCancelamento:    time.Now().UTC().Add(-5 * time.Minute).UnixMilli(),
		PercentualRetencao:   10,
		DestinatarioRetencao: "C",
	})
	_, _ = bc.AdicionarBloco([]Transacao{*bloq}, "C", nil)

	canc, _ := NovaTransacao(TxCancelamento, "ana", "C", 0, bc.ProximoNonce("ana"), DadosCancelamentoReserva{
		ReservaID: "res_4",
		Motivo:    "desistiu em cima da hora",
	})
	if _, err := bc.AdicionarBloco([]Transacao{*canc}, "C", nil); err != nil {
		t.Fatal(err)
	}

	// 4. Consulta consolidada acompanha a identidade "ana" em todas as empresas (A, B e C)
	rep := bc.Reputacao("ana")
	if rep.TotalAvaliacoes != 2 || rep.MediaNotas != 4.0 {
		t.Fatalf("avaliacoes incorretas: total=%d media=%.2f", rep.TotalAvaliacoes, rep.MediaNotas)
	}
	if rep.AusenciasEmbarque != 1 || rep.Denuncias != 1 || rep.CancelamentosTardios != 1 {
		t.Fatalf("contadores incorretos: %+v", rep)
	}
	if len(rep.Historico) != 5 {
		t.Fatalf("esperava 5 registros no historico portavel, veio %d", len(rep.Historico))
	}
}

func TestValidacoesReputacao(t *testing.T) {
	bc := NovaBlockchain("A")

	// Auto-avaliacao bloqueada
	auto, _ := NovaTransacao(TxReputacao, "ana", "ana", 0, 1, DadosReputacao{
		Evento: EventoAvaliacao, EmpresaOrigem: "A", Nota: 5,
	})
	if _, err := bc.AdicionarBloco([]Transacao{*auto}, "A", nil); !errors.Is(err, ErrAutoAvaliacao) {
		t.Fatalf("esperava ErrAutoAvaliacao, veio %v", err)
	}

	// Nota fora da faixa 1..5 bloqueada
	notaRuim, _ := NovaTransacao(TxReputacao, "mot_A", "ana", 0, 1, DadosReputacao{
		Evento: EventoAvaliacao, EmpresaOrigem: "A", Nota: 6,
	})
	if _, err := bc.AdicionarBloco([]Transacao{*notaRuim}, "A", nil); !errors.Is(err, ErrNotaInvalida) {
		t.Fatalf("esperava ErrNotaInvalida, veio %v", err)
	}

	// Avaliacao duplicada para a mesma reserva bloqueada
	av1, _ := NovaTransacao(TxReputacao, "mot_A", "ana", 0, 1, DadosReputacao{
		Evento: EventoAvaliacao, ReservaID: "res_dup", EmpresaOrigem: "A", Nota: 4,
	})
	if _, err := bc.AdicionarBloco([]Transacao{*av1}, "A", nil); err != nil {
		t.Fatal(err)
	}
	avDup, _ := NovaTransacao(TxReputacao, "mot_A", "ana", 0, 2, DadosReputacao{
		Evento: EventoAvaliacao, ReservaID: "res_dup", EmpresaOrigem: "A", Nota: 1,
	})
	if _, err := bc.AdicionarBloco([]Transacao{*avDup}, "A", nil); !errors.Is(err, ErrEventoReputacaoDuplicado) {
		t.Fatalf("esperava ErrEventoReputacaoDuplicado, veio %v", err)
	}
}
