package blockchain

import (
	"errors"
	"fmt"
	"testing"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

type noTesteConsenso struct {
	id       string
	ativo    bool
	ident    *identidade.Identidade
	dir      *identidade.Diretorio
	bc       *Blockchain
	consenso *ConsensoPoA
}

func montarRedeTeste(t *testing.T, ids ...string) map[string]*noTesteConsenso {
	t.Helper()
	rede := NovaRedePermissionada(ids)
	nos := make(map[string]*noTesteConsenso, len(ids))

	// Genesis identico para todos os validadores da rede permissionada
	genesis := NovoBlocoGenesis(ids[0])

	for _, id := range ids {
		ident, err := identidade.NovaIdentidade(identidade.Empresa, id)
		if err != nil {
			t.Fatal(err)
		}
		dir, _ := identidade.NovoDiretorio("")
		nos[id] = &noTesteConsenso{id: id, ativo: true, ident: ident, dir: dir}
	}
	_ = genesis.Assinar(nos[ids[0]].ident)

	// Todos os nos conhecem as chaves publicas de todos os validadores e partem do mesmo genesis
	for _, n := range nos {
		for _, outro := range nos {
			_ = n.dir.Registrar(outro.ident.Publica())
		}
		n.bc = &Blockchain{blocos: []*Bloco{genesis}, estado: NovoEstado()}
		n.consenso = NovoConsensoPoA(n.id, n.ident, n.dir, n.bc, rede)
	}
	return nos
}

func TestConsensoOrdemExataEFalhaDeNoComRecuperacao(t *testing.T) {
	nos := montarRedeTeste(t, "A", "B", "C")

	enviarProposta := func(val string, b *Bloco) (*VotoBloco, error) {
		alvo := nos[val]
		if !alvo.ativo {
			return nil, fmt.Errorf("no %s fora do ar", val)
		}
		return alvo.consenso.ReceberProposta(b)
	}
	propagarCommit := func(val string, conf BlocoConfirmado) {
		alvo := nos[val]
		if alvo.ativo {
			_ = alvo.consenso.ReceberCommit(conf)
		}
	}

	// 1. Todos os 3 nos ativos: A propoe emissao de creditos para ana
	tx1, _ := NovaTransacao(TxEmissao, "A", "ana", 10000, 1, nil)
	_ = tx1.Assinar(nos["A"].ident)
	if _, err := nos["A"].consenso.ProporEConfirmar([]Transacao{*tx1}, enviarProposta, propagarCommit); err != nil {
		t.Fatalf("bloco 1 falhou: %v", err)
	}

	// Todos os 3 nos concordam com o mesmo hash e saldo
	for _, id := range []string{"A", "B", "C"} {
		if nos[id].bc.Tamanho() != 2 || nos[id].bc.Saldo("ana") != 10000 {
			t.Fatalf("no %s divergiu no bloco 1: tam=%d saldo=%d", id, nos[id].bc.Tamanho(), nos[id].bc.Saldo("ana"))
		}
	}

	// 2. No C cai (1 falha em 3 nos = dentro do limite tolerado). B propoe transferencia.
	nos["C"].ativo = false

	tx2, _ := NovaTransacao(TxPagamento, "ana", "mot_B", 4000, 1, nil)
	_ = tx2.Assinar(nos["B"].ident)
	if _, err := nos["B"].consenso.ProporEConfirmar([]Transacao{*tx2}, enviarProposta, propagarCommit); err != nil {
		t.Fatalf("rede deveria continuar com 1 no caido (quorum 2/3): %v", err)
	}

	if nos["A"].bc.UltimoBloco().Hash != nos["B"].bc.UltimoBloco().Hash {
		t.Fatalf("A e B divergiram no bloco 2")
	}
	if nos["A"].bc.Saldo("ana") != 6000 || nos["B"].bc.Saldo("mot_B") != 4000 {
		t.Fatalf("saldos divergentes entre A e B")
	}

	// 3. No C volta e sincroniza (catch-up) a partir de A
	nos["C"].ativo = true
	atualizou, err := nos["C"].bc.SubstituirSeMaiorEValida(nos["A"].bc.Snapshot(), nos["C"].dir)
	if err != nil || !atualizou {
		t.Fatalf("catch-up de C falhou: atualizou=%v err=%v", atualizou, err)
	}
	if nos["C"].bc.UltimoBloco().Hash != nos["A"].bc.UltimoBloco().Hash || nos["C"].bc.Saldo("mot_B") != 4000 {
		t.Fatalf("no C nao convergiu apos recuperacao")
	}

	// 4. B e C caem (2 falhas em 3 nos = acima do limite) -> A nao pode confirmar sozinho
	nos["B"].ativo = false
	nos["C"].ativo = false

	tx3, _ := NovaTransacao(TxPagamento, "ana", "mot_A", 1000, 2, nil)
	_ = tx3.Assinar(nos["A"].ident)
	if _, err := nos["A"].consenso.ProporEConfirmar([]Transacao{*tx3}, enviarProposta, propagarCommit); !errors.Is(err, ErrQuorumInsuficiente) {
		t.Fatalf("esperava ErrQuorumInsuficiente com apenas 1/3 nos ativos, veio %v", err)
	}
}

func TestRedePermissionadaRejeitaNoNaoAutorizado(t *testing.T) {
	nos := montarRedeTeste(t, "A", "B", "C")
	intruso, _ := identidade.NovaIdentidade(identidade.Empresa, "INTRUSO")

	blocoFalso, _ := NovoBloco(nos["A"].bc.UltimoBloco(), nil, "INTRUSO")
	_ = blocoFalso.Assinar(intruso)

	if _, err := nos["A"].consenso.ReceberProposta(blocoFalso); !errors.Is(err, ErrValidadorNaoAutorizado) {
		t.Fatalf("esperava ErrValidadorNaoAutorizado, veio %v", err)
	}
}
