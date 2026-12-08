package blockchain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

func TestAuditoriaIndependenteOffline(t *testing.T) {
	dirDados := t.TempDir()
	idA, _, err := identidade.NovoArmazem(dirDados).CarregarOuCriar(identidade.Empresa, "A")
	if err != nil {
		t.Fatal(err)
	}
	dirID, err := identidade.NovoDiretorio(dirDados)
	if err != nil {
		t.Fatal(err)
	}
	_ = dirID.Registrar(idA.Publica())

	bc, err := CarregarOuCriar(dirDados, "A", idA, dirID)
	if err != nil {
		t.Fatal(err)
	}

	// Emite creditos, bloqueia itinerario, liquida entre 2 motoristas e registra avaliacao
	em, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, 1, nil)
	_ = em.Assinar(idA)
	_, _ = bc.AdicionarBloco([]Transacao{*em}, "A", idA)

	bloq, _ := NovaTransacao(TxBloqueioPagamento, "ana", "escrow:res_audit", 6000, 1, DadosBloqueioPagamento{ReservaID: "res_audit"})
	_ = bloq.Assinar(idA)
	_, _ = bc.AdicionarBloco([]Transacao{*bloq}, "A", idA)

	liq, _ := NovaTransacao(TxLiquidacaoViagem, "A", "escrow:res_audit", 0, 2, DadosLiquidacaoViagem{
		ReservaID: "res_audit",
		Divisoes: []DivisaoPagamento{
			{Empresa: "A", Motorista: "mot_A", Valor: 2500},
			{Empresa: "B", Motorista: "mot_B", Valor: 3500},
		},
	})
	_ = liq.Assinar(idA)
	_, _ = bc.AdicionarBloco([]Transacao{*liq}, "A", idA)

	av, _ := NovaTransacao(TxReputacao, "mot_A", "ana", 0, 1, DadosReputacao{
		Evento: EventoAvaliacao, ReservaID: "res_audit", EmpresaOrigem: "A", Nota: 5,
	})
	_ = av.Assinar(idA)
	_, _ = bc.AdicionarBloco([]Transacao{*av}, "A", idA)

	// Abre auditor offline diretamente do arquivo blockchain.json + diretorio de chaves
	caminhoLedger := filepath.Join(dirDados, "blockchain.json")
	auditor, err := AbrirAuditorOffline(caminhoLedger, dirDados)
	if err != nil {
		t.Fatalf("auditor offline falhou: %v", err)
	}

	// Audita itinerario completo (bloqueio + liquidacao + avaliacao)
	relItin := auditor.AuditarItinerario("res_audit")
	if relItin.Bloqueio == nil || relItin.Bloqueio.Status != "LIQUIDADO" || len(relItin.Eventos) != 3 {
		t.Fatalf("auditoria de itinerario incorreta: %+v", relItin)
	}

	// Audita saldo de mot_B (recebeu 3500 na liquidacao)
	relMotB := auditor.AuditarSaldo("mot_B")
	if relMotB.Saldo != 3500 || len(relMotB.Extrato) != 1 {
		t.Fatalf("auditoria de saldo mot_B incorreta: %+v", relMotB)
	}

	// Audita usuario ana (saldo 4000 + media 5.0)
	relAna := auditor.AuditarUsuario("ana")
	if relAna.Saldo != 4000 || relAna.Reputacao.MediaNotas != 5.0 {
		t.Fatalf("auditoria de usuario ana incorreta: %+v", relAna)
	}

	// Adultera o arquivo blockchain.json em disco -> auditor offline deve rejeitar
	raw, _ := os.ReadFile(caminhoLedger)
	adulterado := strings.Replace(string(raw), `"valor": 10000`, `"valor": 99999`, 1)
	_ = os.WriteFile(caminhoLedger, []byte(adulterado), 0o644)

	if _, err := AbrirAuditorOffline(caminhoLedger, dirDados); err == nil {
		t.Fatalf("auditor offline deveria rejeitar blockchain.json adulterado")
	}
}
