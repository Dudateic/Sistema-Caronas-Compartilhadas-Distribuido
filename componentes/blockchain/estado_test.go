package blockchain

import (
	"errors"
	"testing"
)

func TestEmissaoTransferenciaESaldos(t *testing.T) {
	bc := NovaBlockchain("A")

	// Emite 10000 centavos (R$ 100,00) para ana
	emissao, err := NovaTransacao(TxEmissao, "A", "ana", 10000, bc.ProximoNonce("A"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bc.AdicionarBloco([]Transacao{*emissao}, "A", nil); err != nil {
		t.Fatalf("emissao falhou: %v", err)
	}
	if got := bc.Saldo("ana"); got != 10000 {
		t.Fatalf("saldo ana esperado 10000, veio %d", got)
	}

	// Ana transfere 3500 para motorista_joao
	transf, err := NovaTransacao(TxPagamento, "ana", "motorista_joao", 3500, bc.ProximoNonce("ana"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bc.AdicionarBloco([]Transacao{*transf}, "A", nil); err != nil {
		t.Fatalf("transferencia falhou: %v", err)
	}

	if bc.Saldo("ana") != 6500 || bc.Saldo("motorista_joao") != 3500 {
		t.Fatalf("saldos incorretos: ana=%d joao=%d", bc.Saldo("ana"), bc.Saldo("motorista_joao"))
	}
	if bc.Nonce("ana") != 1 {
		t.Fatalf("nonce ana esperado 1, veio %d", bc.Nonce("ana"))
	}
}

func TestBloqueiaGastoDuploNoMesmoBloco(t *testing.T) {
	bc := NovaBlockchain("A")

	emissao, _ := NovaTransacao(TxEmissao, "A", "ana", 5000, 1, nil)
	_, _ = bc.AdicionarBloco([]Transacao{*emissao}, "A", nil)

	// Ana tem 5000 e tenta gastar 4000 duas vezes no mesmo bloco (nonces 1 e 2)
	tx1, _ := NovaTransacao(TxPagamento, "ana", "bia", 4000, 1, nil)
	tx2, _ := NovaTransacao(TxPagamento, "ana", "caio", 4000, 2, nil)

	if _, err := bc.AdicionarBloco([]Transacao{*tx1, *tx2}, "A", nil); !errors.Is(err, ErrSaldoInsuficiente) {
		t.Fatalf("gasto duplo no mesmo bloco deveria falhar com ErrSaldoInsuficiente, veio %v", err)
	}

	// Atomicidade: o bloco inteiro foi rejeitado, entao saldos e nonces permanecem intactos
	if bc.Saldo("ana") != 5000 || bc.Saldo("bia") != 0 || bc.Saldo("caio") != 0 || bc.Nonce("ana") != 0 {
		t.Fatalf("estado corrompido apos rejeicao atomica: ana=%d bia=%d caio=%d nonce=%d",
			bc.Saldo("ana"), bc.Saldo("bia"), bc.Saldo("caio"), bc.Nonce("ana"))
	}
}

func TestBloqueiaGastoDuploPorReplayENonceForaDeOrdem(t *testing.T) {
	bc := NovaBlockchain("A")

	emissao, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, 1, nil)
	_, _ = bc.AdicionarBloco([]Transacao{*emissao}, "A", nil)

	tx1, _ := NovaTransacao(TxPagamento, "ana", "bia", 2000, 1, nil)
	if _, err := bc.AdicionarBloco([]Transacao{*tx1}, "A", nil); err != nil {
		t.Fatal(err)
	}

	// Reenvio da mesma transacao (replay / nonce repetido)
	if _, err := bc.AdicionarBloco([]Transacao{*tx1}, "A", nil); !errors.Is(err, ErrGastoDuplo) {
		t.Fatalf("replay deveria falhar com ErrGastoDuplo, veio %v", err)
	}

	// Nonce pulado (esperava 2, enviou 3)
	txFutura, _ := NovaTransacao(TxPagamento, "ana", "bia", 1000, 3, nil)
	if _, err := bc.AdicionarBloco([]Transacao{*txFutura}, "A", nil); !errors.Is(err, ErrNonceInvalido) {
		t.Fatalf("nonce pulado deveria falhar com ErrNonceInvalido, veio %v", err)
	}
}
