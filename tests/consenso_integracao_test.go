package tests

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

type noBC struct {
	id       string
	dirDados string
	ident    *identidade.Identidade
	dirID    *identidade.Diretorio
	verif    *identidade.Verificador
	bc       *blockchain.Blockchain
	consenso *blockchain.ConsensoPoA
	cliente  *blockchain.ClienteConsensoHTTP
	srv      *httptest.Server
}

func TestConsensoPoAIntegradoSobreHTTP(t *testing.T) {
	ids := []string{"A", "B", "C"}
	rede := blockchain.NovaRedePermissionada(ids)
	nos := make(map[string]*noBC, len(ids))

	// 1. Cria identidades, diretorios e blockchains com o mesmo genesis deterministico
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

	// Registra chaves publicas de todas as empresas em todos os diretorios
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

	// Conecta os clientes HTTP entre si
	for _, n := range nos {
		pares := map[string]string{}
		for _, outro := range nos {
			if outro.id != n.id {
				pares[outro.id] = outro.srv.URL
			}
		}
		n.cliente = blockchain.NovoClienteConsensoHTTP(n.ident, pares, time.Second)
	}

	// 2. Todos ativos: A propoe emissao via HTTP -> B e C votam -> commit propagado
	tx1, _ := blockchain.NovaTransacao(blockchain.TxEmissao, "A", "ana", 10000, 1, nil)
	_ = tx1.Assinar(nos["A"].ident)
	if _, err := nos["A"].consenso.ProporEConfirmar(
		[]blockchain.Transacao{*tx1},
		nos["A"].cliente.EnviarProposta,
		nos["A"].cliente.PropagarCommit,
	); err != nil {
		t.Fatalf("proposta HTTP com 3 nos falhou: %v", err)
	}

	for _, id := range ids {
		if nos[id].bc.Tamanho() != 2 || nos[id].bc.Saldo("ana") != 10000 {
			t.Fatalf("no %s divergiu apos bloco 1: tam=%d saldo=%d", id, nos[id].bc.Tamanho(), nos[id].bc.Saldo("ana"))
		}
	}

	// 3. No C cai (fecha servidor HTTP). B propoe pagamento -> A e B fecham quorum 2/3.
	nos["C"].srv.Close()

	tx2, _ := blockchain.NovaTransacao(blockchain.TxPagamento, "ana", "mot_B", 3500, 1, nil)
	_ = tx2.Assinar(nos["B"].ident)
	if _, err := nos["B"].consenso.ProporEConfirmar(
		[]blockchain.Transacao{*tx2},
		nos["B"].cliente.EnviarProposta,
		nos["B"].cliente.PropagarCommit,
	); err != nil {
		t.Fatalf("proposta HTTP com 1 no caido deveria passar (quorum 2/3): %v", err)
	}

	if nos["A"].bc.UltimoBloco().Hash != nos["B"].bc.UltimoBloco().Hash {
		t.Fatalf("A e B divergiram apos bloco 2")
	}

	// 4. No C volta e faz catch-up via GET /api/v1/blockchain
	if !nos["C"].cliente.SincronizarComPares(nos["C"].bc, nos["C"].dirID) {
		t.Fatalf("catch-up HTTP de C nao atualizou a cadeia")
	}
	if nos["C"].bc.UltimoBloco().Hash != nos["A"].bc.UltimoBloco().Hash || nos["C"].bc.Saldo("mot_B") != 3500 {
		t.Fatalf("no C nao convergiu apos catch-up HTTP")
	}
}
