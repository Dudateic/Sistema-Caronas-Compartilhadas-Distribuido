package blockchain

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

func criarTxTeste(t *testing.T, remetente, destinatario string, valor int64, nonce uint64) Transacao {
	t.Helper()
	tx, err := NovaTransacao(TxReserva, remetente, destinatario, valor, nonce, map[string]any{
		"origem":  "Feira",
		"destino": "Salvador",
	})
	if err != nil {
		t.Fatalf("falha ao criar transacao: %v", err)
	}
	return *tx
}

func TestBlockchainIntegradaComIdentidadeEPersistencia(t *testing.T) {
	dirDados := t.TempDir()
	idA, _, err := identidade.NovoArmazem(dirDados).CarregarOuCriar(identidade.Empresa, "A")
	if err != nil {
		t.Fatal(err)
	}
	dirID, err := identidade.NovoDiretorio(dirDados)
	if err != nil {
		t.Fatal(err)
	}
	if err := dirID.Registrar(idA.Publica()); err != nil {
		t.Fatal(err)
	}

	bc, err := CarregarOuCriar(dirDados, "A", idA, dirID)
	if err != nil {
		t.Fatalf("criar blockchain: %v", err)
	}

	// Bloco 1: emissao inicial de creditos para ana e bia
	em1, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, 1, nil)
	_ = em1.Assinar(idA)
	em2, _ := NovaTransacao(TxEmissao, "A", "bia", 10000, 2, nil)
	_ = em2.Assinar(idA)
	if _, err := bc.AdicionarBloco([]Transacao{*em1, *em2}, "A", idA); err != nil {
		t.Fatalf("emissao inicial: %v", err)
	}

	// Bloco 2: primeira transacao de ana (nonce 1)
	tx1 := criarTxTeste(t, "ana", "A", 2500, 1)
	if err := tx1.Assinar(idA); err != nil {
		t.Fatal(err)
	}
	if _, err := bc.AdicionarBloco([]Transacao{tx1}, "A", idA); err != nil {
		t.Fatalf("adicionar bloco 2: %v", err)
	}

	// Bloco 3: primeira transacao de bia (nonce 1)
	tx2 := criarTxTeste(t, "bia", "A", 3000, 1)
	if err := tx2.Assinar(idA); err != nil {
		t.Fatal(err)
	}
	if _, err := bc.AdicionarBloco([]Transacao{tx2}, "A", idA); err != nil {
		t.Fatalf("adicionar bloco 3: %v", err)
	}

	// Recarrega do disco e valida hashes + assinaturas Ed25519 + saldos
	bcRecarregada, err := CarregarOuCriar(dirDados, "A", idA, dirID)
	if err != nil {
		t.Fatalf("recarregar blockchain: %v", err)
	}
	if bcRecarregada.Tamanho() != 4 {
		t.Fatalf("esperava 4 blocos (genesis + 3), veio %d", bcRecarregada.Tamanho())
	}
	if err := bcRecarregada.ValidarCadeia(dirID); err != nil {
		t.Fatalf("cadeia recarregada deveria ser valida: %v", err)
	}
	if bcRecarregada.Saldo("ana") != 7500 || bcRecarregada.Saldo("bia") != 7000 {
		t.Fatalf("saldos apos recarga incorretos: ana=%d bia=%d",
			bcRecarregada.Saldo("ana"), bcRecarregada.Saldo("bia"))
	}

	// 1. Adulteracao de transacao no bloco 2 sem recalcular hash
	bcRecarregada.blocos[2].Transacoes[0].Valor = 99999
	if err := bcRecarregada.ValidarCadeia(dirID); !errors.Is(err, ErrHashTransacaoInvalido) {
		t.Fatalf("esperava ErrHashTransacaoInvalido, veio %v", err)
	}

	// 2. Recalcula hash da tx, mas nao a raiz Merkle do bloco 2
	bcRecarregada.blocos[2].Transacoes[0].ID, _ = bcRecarregada.blocos[2].Transacoes[0].CalcularHash()
	_ = bcRecarregada.blocos[2].Transacoes[0].Assinar(idA)
	if err := bcRecarregada.ValidarCadeia(dirID); !errors.Is(err, ErrRaizTransacoesInvalida) {
		t.Fatalf("esperava ErrRaizTransacoesInvalida, veio %v", err)
	}

	// 3. Recalcula raiz, hash e assinatura do bloco 2 -> quebra elo com bloco 3
	bcRecarregada.blocos[2].RaizTransacoes = CalcularRaizTransacoes(bcRecarregada.blocos[2].Transacoes)
	bcRecarregada.blocos[2].Hash = bcRecarregada.blocos[2].CalcularHash()
	_ = bcRecarregada.blocos[2].Assinar(idA)
	if err := bcRecarregada.ValidarCadeia(dirID); !errors.Is(err, ErrHashAnteriorInvalido) {
		t.Fatalf("esperava ErrHashAnteriorInvalido, veio %v", err)
	}
}

func TestConcorrenciaBlockchain(t *testing.T) {
	bc := NovaBlockchain("A")
	var wg sync.WaitGroup
	for i := 1; i <= 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			emissor := fmt.Sprintf("emissor_%d", n)
			tx, err := NovaTransacao(TxEmissao, emissor, "ana", int64(n*100), 1, nil)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := bc.AdicionarBloco([]Transacao{*tx}, "A", nil); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()

	if bc.Tamanho() != 21 {
		t.Fatalf("esperava 21 blocos, veio %d", bc.Tamanho())
	}
	if err := bc.ValidarCadeia(nil); err != nil {
		t.Fatalf("cadeia concorrente invalida: %v", err)
	}
	// Soma de 100 + 200 + ... + 2000 = 21000
	if got := bc.Saldo("ana"); got != 21000 {
		t.Fatalf("saldo ana esperado 21000, veio %d", got)
	}
}
