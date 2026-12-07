package servicos

import (
	"context"
	"net/http"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
)

var (
	InstanciaBlockchain *blockchain.Blockchain
	InstanciaRedeBC     *blockchain.RedePermissionada
	InstanciaConsenso   *blockchain.ConsensoPoA
	InstanciaClienteBC  *blockchain.ClienteConsensoHTTP
)

// InicializarBlockchain carrega/cria a blockchain, configura a rede permissionada
// (empresa local + pares) e inicializa o motor de consenso PoA.
func InicializarBlockchain() error {
	bc, err := blockchain.CarregarOuCriar(DiretorioDados, Config.Empresa, IdentidadeLocal, DiretorioIdentidades)
	if err != nil {
		return err
	}

	validadores := make([]string, 0, len(Config.Pares)+1)
	validadores = append(validadores, Config.Empresa)
	for nome := range Config.Pares {
		validadores = append(validadores, nome)
	}

	InstanciaBlockchain = bc
	InstanciaRedeBC = blockchain.NovaRedePermissionada(validadores)
	InstanciaConsenso = blockchain.NovoConsensoPoA(
		Config.Empresa,
		IdentidadeLocal,
		DiretorioIdentidades,
		InstanciaBlockchain,
		InstanciaRedeBC,
	)
	InstanciaClienteBC = blockchain.NovoClienteConsensoHTTP(IdentidadeLocal, Config.Pares, Config.TimeoutPar)
	return nil
}

// SincronizarBlockchainPares faz catch-up da cadeia a partir dos nos parceiros ativos.
func SincronizarBlockchainPares() bool {
	if InstanciaClienteBC == nil || InstanciaBlockchain == nil {
		return false
	}
	return InstanciaClienteBC.SincronizarComPares(InstanciaBlockchain, DiretorioIdentidades)
}

func EmitirCreditos(destinatario string, valor int64) (*blockchain.Bloco, error) {
	return RegistrarEventoBlockchain(blockchain.TxEmissao, Config.Empresa, destinatario, valor, nil)
}

func TransferirCreditos(remetente, destinatario string, valor int64, dados any) (*blockchain.Bloco, error) {
	return RegistrarEventoBlockchain(blockchain.TxPagamento, remetente, destinatario, valor, dados)
}

func BloquearPagamentoItinerario(passageiro, reservaID string, valorTotal int64, trechos any) (*blockchain.Bloco, error) {
	dados := blockchain.DadosBloqueioPagamento{ReservaID: reservaID, Trechos: trechos}
	return RegistrarEventoBlockchain(blockchain.TxBloqueioPagamento, passageiro, "escrow:"+reservaID, valorTotal, dados)
}

func LiquidarPagamentoItinerario(reservaID string, divisoes []blockchain.DivisaoPagamento) (*blockchain.Bloco, error) {
	dados := blockchain.DadosLiquidacaoViagem{ReservaID: reservaID, Divisoes: divisoes}
	return RegistrarEventoBlockchain(blockchain.TxLiquidacaoViagem, Config.Empresa, "escrow:"+reservaID, 0, dados)
}

func CancelarReservaBlockchain(solicitante, reservaID, motivo string) (*blockchain.Bloco, error) {
	dados := blockchain.DadosCancelamentoReserva{ReservaID: reservaID, Motivo: motivo}
	return RegistrarEventoBlockchain(blockchain.TxCancelamento, solicitante, Config.Empresa, 0, dados)
}

func RegistrarReputacao(autor, usuarioAlvo string, evento blockchain.TipoEventoReputacao, reservaID string, nota int, motivo string) (*blockchain.Bloco, error) {
	dados := blockchain.DadosReputacao{
		Evento:        evento,
		ReservaID:     reservaID,
		EmpresaOrigem: Config.Empresa,
		Nota:          nota,
		Motivo:        motivo,
	}
	return RegistrarEventoBlockchain(blockchain.TxReputacao, autor, usuarioAlvo, 0, dados)
}

// RegistrarEventoBlockchain cria, assina e confirma a transacao via Consenso PoA
// (quando ha pares configurados) ou localmente em modo no unico.
func RegistrarEventoBlockchain(tipo blockchain.TipoTransacao, remetente, destinatario string, valor int64, dados any) (*blockchain.Bloco, error) {
	if InstanciaBlockchain == nil {
		return nil, blockchain.ErrCadeiaVazia
	}
	nonce := InstanciaBlockchain.ProximoNonce(remetente)
	tx, err := blockchain.NovaTransacao(tipo, remetente, destinatario, valor, nonce, dados)
	if err != nil {
		return nil, err
	}
	if IdentidadeLocal != nil {
		if err := tx.Assinar(IdentidadeLocal); err != nil {
			return nil, err
		}
	}

	if InstanciaConsenso != nil && InstanciaClienteBC != nil && len(Config.Pares) > 0 && IdentidadeLocal != nil {
		conf, err := InstanciaConsenso.ProporEConfirmar(
			[]blockchain.Transacao{*tx},
			InstanciaClienteBC.EnviarProposta,
			InstanciaClienteBC.PropagarCommit,
		)
		if err != nil {
			return nil, err
		}
		return conf.Bloco, nil
	}

	return InstanciaBlockchain.AdicionarBloco([]blockchain.Transacao{*tx}, Config.Empresa, IdentidadeLocal)
}

func RegistrarRotasBlockchain(mux *http.ServeMux) {
	h := blockchain.NovoHandlersHTTP(InstanciaBlockchain, InstanciaConsenso, DiretorioIdentidades, VerificadorIdentidades)
	h.RegistrarRotas(mux)
}

// IniciarSincronizacaoBlockchain inicia o loop automatico de recuperacao de nos
// e rejeicao de pares que propaguem historicos adulterados.
func IniciarSincronizacaoBlockchain(ctx context.Context, intervalo time.Duration) {
	if InstanciaClienteBC == nil || InstanciaBlockchain == nil {
		return
	}
	InstanciaClienteBC.IniciarSincronizacaoAutomatica(ctx, InstanciaBlockchain, DiretorioIdentidades, intervalo)
}

// ConfirmarReservaComPagamento coordena a confirmacao atomica do 2PC com o
// bloqueio de creditos no ledger, garantindo consistencia entre assento e saldo.
func ConfirmarReservaComPagamento(
	passageiro, reservaID string,
	valorTotal, prazoCancelamento, percentualRetencao int64,
	divisoes []blockchain.DivisaoPagamento,
	trechos any,
	executar2PC func() error,
	compensar2PC func() error,
) (*blockchain.Bloco, error) {
	if InstanciaBlockchain == nil {
		return nil, blockchain.ErrCadeiaVazia
	}

	// 1. Pre-checagem de saldo antes de travar assentos no 2PC
	if InstanciaBlockchain.Saldo(passageiro) < valorTotal {
		return nil, blockchain.ErrSaldoInsuficiente
	}

	// 2. Executa a confirmacao atomica da reserva (2PC entre empresas)
	if err := executar2PC(); err != nil {
		return nil, err
	}

	// 3. Compromete os creditos no ledger (escrow) via consenso
	dados := blockchain.DadosBloqueioPagamento{
		ReservaID:          reservaID,
		PrazoCancelamento:  prazoCancelamento,
		PercentualRetencao: percentualRetencao,
		Divisoes:           divisoes,
		Trechos:            trechos,
	}
	bloco, err := RegistrarEventoBlockchain(
		blockchain.TxBloqueioPagamento,
		passageiro,
		"escrow:"+reservaID,
		valorTotal,
		dados,
	)
	if err != nil {
		// Compensacao: se o ledger recusou (ex.: corrida de saldo ou sem quorum), desfaz a reserva
		if compensar2PC != nil {
			_ = compensar2PC()
		}
		return nil, err
	}
	return bloco, nil
}
