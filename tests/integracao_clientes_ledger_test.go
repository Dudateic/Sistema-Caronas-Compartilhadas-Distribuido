package tests

import (
	"errors"
	"testing"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/cliente_servidor"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/servicos"
)

type operacaoReservaCliente struct {
	ReservaID string `json:"reserva_id"`
	Valor     int64  `json:"valor"`
}

func TestIntegracaoClienteAssinadoCom2PCeLedger(t *testing.T) {
	dirServidor := t.TempDir()
	dirCliente := t.TempDir()

	// 1. Setup do servidor (identidade, diretorio, verificador e blockchain)
	idEmp, _, err := identidade.NovoArmazem(dirServidor).CarregarOuCriar(identidade.Empresa, "A")
	if err != nil {
		t.Fatal(err)
	}
	dirID, err := identidade.NovoDiretorio(dirServidor)
	if err != nil {
		t.Fatal(err)
	}
	_ = dirID.Registrar(idEmp.Publica())

	bc, err := blockchain.CarregarOuCriar(dirServidor, "A", idEmp, dirID)
	if err != nil {
		t.Fatal(err)
	}

	servicos.Config.Empresa = "A"
	servicos.Config.Pares = nil
	servicos.IdentidadeLocal = idEmp
	servicos.DiretorioIdentidades = dirID
	servicos.VerificadorIdentidades = identidade.NovoVerificador(dirID, 2*time.Minute)
	servicos.InstanciaBlockchain = bc

	// 2. Passageiro cria/carrega chave privada localmente e registra chave publica no servidor
	idPass, nova, err := cliente_servidor.CarregarIdentidadeCliente(dirCliente, identidade.Passageiro, "ana")
	if err != nil || !nova {
		t.Fatalf("falha ao criar chave local do passageiro: nova=%v err=%v", nova, err)
	}
	if err := dirID.Registrar(idPass.Publica()); err != nil {
		t.Fatal(err)
	}

	// Emite saldo inicial para ana (R$ 50,00 = 5000 centavos)
	if _, err := servicos.EmitirCreditos("ana", 5000); err != nil {
		t.Fatal(err)
	}

	// 3. Passageiro assina a operacao de reserva antes de enviar
	pacote, err := cliente_servidor.AssinarOperacao(idPass, operacaoReservaCliente{
		ReservaID: "res_int_01",
		Valor:     3000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4. Servidor verifica a assinatura do cliente
	var op operacaoReservaCliente
	signatario, err := cliente_servidor.VerificarOperacaoCliente(
		servicos.VerificadorIdentidades,
		pacote,
		identidade.Passageiro,
		&op,
	)
	if err != nil || signatario != "ana" {
		t.Fatalf("verificacao da assinatura do cliente falhou: sig=%s err=%v", signatario, err)
	}

	// 5. Servidor confirma reserva no 2PC + bloqueio no ledger de forma consistente
	reservaConfirmada2PC := false
	_, err = servicos.ConfirmarReservaComPagamento(
		signatario,
		op.ReservaID,
		op.Valor,
		time.Now().UTC().Add(1*time.Hour).UnixMilli(),
		20,
		[]blockchain.DivisaoPagamento{{Empresa: "A", Motorista: "mot_A", Valor: 3000}},
		nil,
		func() error {
			reservaConfirmada2PC = true
			return nil
		},
		func() error {
			reservaConfirmada2PC = false
			return nil
		},
	)
	if err != nil || !reservaConfirmada2PC {
		t.Fatalf("confirmacao consistente falhou: 2pc=%v err=%v", reservaConfirmada2PC, err)
	}
	if bc.Saldo("ana") != 2000 {
		t.Fatalf("saldo ana esperado 2000 apos bloqueio, veio %d", bc.Saldo("ana"))
	}

	// 6. Tentativa de nova reserva acima do saldo (3000 > 2000) -> bloqueada ANTES de rodar 2PC
	rodou2PC := false
	_, err = servicos.ConfirmarReservaComPagamento(
		"ana", "res_int_02", 3000, 0, 0, nil, nil,
		func() error { rodou2PC = true; return nil },
		nil,
	)
	if !errors.Is(err, blockchain.ErrSaldoInsuficiente) || rodou2PC {
		t.Fatalf("deveria barrar por saldo insuficiente sem executar 2PC: rodou2PC=%v err=%v", rodou2PC, err)
	}
}
