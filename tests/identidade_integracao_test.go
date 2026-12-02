package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/modelos"
)

func TestIntegracaoIdentidadeREST(t *testing.T) {
	c := novoConsorcio(t, "A", "B")

	// 1. Endpoint GET /api/v1/identidade expõe a chave pública correta de B
	pubB, err := c.nos["A"].cliente.ConsultarIdentidade(c.url("B"))
	if err != nil {
		t.Fatalf("falha ao consultar /api/v1/identidade em B: %v", err)
	}
	if pubB.ID != "B" || pubB.Impressao != c.nos["B"].ident.Impressao() {
		t.Fatalf("identidade inesperada de B: %+v", pubB)
	}

	// 2. Fluxo normal (2PC) funciona com requisições assinadas entre A e B
	idCaronaB := c.nos["B"].publicar(t, []string{"Feira", "Salvador"}, 2, 25)
	ok, motivo := c.nos["A"].reservar("ana", trecho("B", idCaronaB, "Feira", "Salvador"))
	if !ok {
		t.Fatalf("reserva assinada A->B deveria passar, falhou: %s", motivo)
	}
	c.invariantes(t)

	urlAbortB := c.url("B") + "/api/v1/transacoes/abort"

	// 3. Payload JSON puro (sem EnvelopeAssinado) deve ser barrado com 401
	corpoPuro, _ := json.Marshal(modelos.DecisaoRequest{TxID: "tx_sem_assinatura"})
	resp, err := http.Post(urlAbortB, "application/json", bytes.NewReader(corpoPuro))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("payload sem assinatura deveria retornar 401, retornou %d", resp.StatusCode)
	}

	// 4. Empresa intrusa (chave não registrada no diretório de B) deve receber 401
	intrusa, err := identidade.NovaIdentidade(identidade.Empresa, "INTRUSA")
	if err != nil {
		t.Fatal(err)
	}
	envIntrusa, err := intrusa.Assinar(modelos.DecisaoRequest{TxID: "tx_intrusa"})
	if err != nil {
		t.Fatal(err)
	}
	corpoIntrusa, _ := json.Marshal(envIntrusa)
	resp, err = http.Post(urlAbortB, "application/json", bytes.NewReader(corpoIntrusa))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("empresa intrusa deveria retornar 401, retornou %d", resp.StatusCode)
	}

	// 5. Envelope válido de A é aceito na 1ª vez (200) e barrado como replay na 2ª (401)
	envValido, err := c.nos["A"].ident.Assinar(modelos.DecisaoRequest{TxID: "tx_replay"})
	if err != nil {
		t.Fatal(err)
	}
	corpoValido, _ := json.Marshal(envValido)

	resp1, err := http.Post(urlAbortB, "application/json", bytes.NewReader(corpoValido))
	if err != nil {
		t.Fatal(err)
	}
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Errorf("1º envio assinado deveria retornar 200, retornou %d", resp1.StatusCode)
	}

	resp2, err := http.Post(urlAbortB, "application/json", bytes.NewReader(corpoValido))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Errorf("replay do mesmo envelope deveria retornar 401, retornou %d", resp2.StatusCode)
	}

	// 6. Após revogar A em B, novos envelopes de A passam a ser recusados (401)
	if err := c.nos["B"].dirID.Revogar(identidade.Empresa, "A"); err != nil {
		t.Fatalf("falha ao revogar A em B: %v", err)
	}
	envAposRevogacao, err := c.nos["A"].ident.Assinar(modelos.DecisaoRequest{TxID: "tx_revogada"})
	if err != nil {
		t.Fatal(err)
	}
	corpoRevogado, _ := json.Marshal(envAposRevogacao)
	resp3, err := http.Post(urlAbortB, "application/json", bytes.NewReader(corpoRevogado))
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusUnauthorized {
		t.Errorf("empresa revogada deveria retornar 401, retornou %d", resp3.StatusCode)
	}
}
