package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

func montarClusterHTTP(t *testing.T, ids ...string) map[string]*noBC {
	t.Helper()
	rede := blockchain.NovaRedePermissionada(ids)
	nos := make(map[string]*noBC, len(ids))

	for _, id := range ids {
		dirDados := filepath.Join(t.TempDir(), "emp_"+id)
		ident, _, err := identidade.NovoArmazem(dirDados).CarregarOuCriar(identidade.Empresa, id)
		if err != nil {
			t.Fatal(err)
		}
		dirID, err := identidade.NovoDiretorio(dirDados)
		if err != nil {
			t.Fatal(err)
		}
		nos[id] = &noBC{id: id, dirDados: dirDados, ident: ident, dirID: dirID}
	}

	for _, n := range nos {
		for _, outro := range nos {
			if err := n.dirID.Registrar(outro.ident.Publica()); err != nil {
				t.Fatal(err)
			}
		}
		bc, err := blockchain.CarregarOuCriar(n.dirDados, n.id, n.ident, n.dirID)
		if err != nil {
			t.Fatal(err)
		}
		n.bc = bc
		n.verif = identidade.NovoVerificador(n.dirID, 2*time.Minute)
		n.consenso = blockchain.NovoConsensoPoA(n.id, n.ident, n.dirID, n.bc, rede)

		mux := http.NewServeMux()
		blockchain.NovoHandlersHTTP(n.bc, n.consenso, n.dirID, n.verif).RegistrarRotas(mux)
		n.srv = httptest.NewServer(mux)
		t.Cleanup(n.srv.Close)
	}

	for _, n := range nos {
		pares := map[string]string{}
		for _, outro := range nos {
			if outro.id != n.id {
				pares[outro.id] = outro.srv.URL
			}
		}
		n.cliente = blockchain.NovoClienteConsensoHTTP(n.ident, pares, time.Second)
	}
	return nos
}

func TestRecuperacaoAutomaticaDeNoInterrompido(t *testing.T) {
	nos := montarClusterHTTP(t, "A", "B", "C")

	// 1. Interrompe no C antes de novas transacoes
	nos["C"].srv.Close()

	// 2. A e B continuam operando com quorum 2/3
	tx1, _ := blockchain.NovaTransacao(blockchain.TxEmissao, "A", "ana", 10000, 1, nil)
	_ = tx1.Assinar(nos["A"].ident)
	if _, err := nos["A"].consenso.ProporEConfirmar(
		[]blockchain.Transacao{*tx1},
		nos["A"].cliente.EnviarProposta,
		nos["A"].cliente.PropagarCommit,
	); err != nil {
		t.Fatalf("bloco 1 falhou: %v", err)
	}

	tx2, _ := blockchain.NovaTransacao(blockchain.TxPagamento, "ana", "mot_B", 2500, 1, nil)
	_ = tx2.Assinar(nos["B"].ident)
	if _, err := nos["B"].consenso.ProporEConfirmar(
		[]blockchain.Transacao{*tx2},
		nos["B"].cliente.EnviarProposta,
		nos["B"].cliente.PropagarCommit,
	); err != nil {
		t.Fatalf("bloco 2 falhou: %v", err)
	}

	if nos["C"].bc.Tamanho() != 1 {
		t.Fatalf("no C interrompido ainda deveria estar no genesis, tamanho=%d", nos["C"].bc.Tamanho())
	}

	// 3. No C volta a operar com sincronizacao automatica em background
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	nos["C"].cliente.IniciarSincronizacaoAutomatica(ctx, nos["C"].bc, nos["C"].dirID, 30*time.Millisecond)

	esperar(t, 2*time.Second, "no C sincronizar automaticamente com A e B", func() bool {
		return nos["C"].bc.Tamanho() == 3 &&
			nos["C"].bc.UltimoBloco().Hash == nos["A"].bc.UltimoBloco().Hash &&
			nos["C"].bc.Saldo("mot_B") == 2500
	})
}

func TestDetectaERejeitaNoQuePropagaHistoricoAdulterado(t *testing.T) {
	nos := montarClusterHTTP(t, "A", "B", "C")

	// 1. Bloco 1 legitimo confirmado nos 3 nos
	tx1, _ := blockchain.NovaTransacao(blockchain.TxEmissao, "A", "ana", 10000, 1, nil)
	_ = tx1.Assinar(nos["A"].ident)
	if _, err := nos["A"].consenso.ProporEConfirmar(
		[]blockchain.Transacao{*tx1},
		nos["A"].cliente.EnviarProposta,
		nos["A"].cliente.PropagarCommit,
	); err != nil {
		t.Fatal(err)
	}

	// 2. No C cria um bloco extra local e adultera o valor do bloco 1 (tentando propagar cadeia maior adulterada)
	txExtra, _ := blockchain.NovaTransacao(blockchain.TxPagamento, "ana", "C", 1000, 1, nil)
	_ = txExtra.Assinar(nos["C"].ident)
	if _, err := nos["C"].bc.AdicionarBloco([]blockchain.Transacao{*txExtra}, "C", nos["C"].ident); err != nil {
		t.Fatal(err)
	}
	// Adultera o bloco 1 diretamente no snapshot servido por C
	blocosC := nos["C"].bc.Snapshot()
	blocosC[1].Transacoes[0].Valor = 999999999

	// 3. No A executa sincronizacao: deve detectar adulteracao em C, rejeitar cadeia e colocar C em quarentena
	if atualizou := nos["A"].cliente.SincronizarComPares(nos["A"].bc, nos["A"].dirID); atualizou {
		t.Fatalf("no A nao poderia aceitar cadeia adulterada de C")
	}

	// Cadeia de A permanece integra e inalterada
	if nos["A"].bc.Tamanho() != 2 || nos["A"].bc.Saldo("ana") != 10000 {
		t.Fatalf("cadeia de A foi afetada pela adulteracao: tam=%d saldo=%d", nos["A"].bc.Tamanho(), nos["A"].bc.Saldo("ana"))
	}

	// C foi marcado como rejeitado em A e revogado no diretorio local de A
	if motivo, rej := nos["A"].cliente.EhRejeitado("C"); !rej || motivo == "" {
		t.Fatalf("no C deveria ter sido rejeitado automaticamente em A")
	}
	if info, ok := nos["A"].dirID.Buscar(identidade.Empresa, "C"); !ok || !info.Revogada {
		t.Fatalf("identidade de C deveria ter sido revogada em A apos propagar historico adulterado")
	}

	// 4. Novas propostas assinadas por C passam a ser recusadas por A com 401 Unauthorized
	blocoNovoC, _ := blockchain.NovoBloco(nos["A"].bc.UltimoBloco(), nil, "C")
	_ = blocoNovoC.Assinar(nos["C"].ident)
	envC, _ := nos["C"].ident.Assinar(blocoNovoC)
	corpo, _ := json.Marshal(envC)

	resp, err := http.Post(nos["A"].srv.URL+"/api/v1/blockchain/proposta", "application/json", bytes.NewReader(corpo))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("proposta de no rejeitado/revogado deveria retornar 401, retornou %d", resp.StatusCode)
	}
}
