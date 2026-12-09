package servicos

import (
	"fmt"
	"strconv"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/modelos"
)

// ExecutarReservaComLedger envolve a confirmacao do 2PC com o bloqueio de
// creditos em escrow no ledger. Se o ledger falhar apos o 2PC, executa
// compensar2PC para liberar assentos/estado.
func ExecutarReservaComLedger(
	passageiro string,
	reservaID int,
	itinerario modelos.Itinerario,
	prazoCancelamento int64,
	percentualRetencao int64,
	executar2PC func() error,
	compensar2PC func() error,
) (*blockchain.Bloco, error) {
	valorCentavos := int64(itinerario.PrecoTotal * 100)
	divisoes := make([]blockchain.DivisaoPagamento, 0, len(itinerario.Trechos))
	for _, tr := range itinerario.Trechos {
		divisoes = append(divisoes, blockchain.DivisaoPagamento{
			Empresa:   tr.Empresa,
			Motorista: tr.Motorista,
			Valor:     int64(tr.Preco * 100),
		})
	}

	return ConfirmarReservaComPagamento(
		passageiro,
		strconv.Itoa(reservaID),
		valorCentavos,
		prazoCancelamento,
		percentualRetencao,
		divisoes,
		itinerario.Trechos,
		executar2PC,
		compensar2PC,
	)
}

// CancelarNoLedger registra o cancelamento de reserva/carona na blockchain.
func CancelarNoLedger(solicitante string, reservaID int, motivo string) (*blockchain.Bloco, error) {
	if InstanciaBlockchain == nil {
		return nil, nil
	}
	return CancelarReservaBlockchain(solicitante, strconv.Itoa(reservaID), motivo)
}

// LiquidarViagemNoLedger libera os creditos em escrow aos motoristas quando a
// viagem e concluida.
func LiquidarViagemNoLedger(reservaID int, itinerario modelos.Itinerario) (*blockchain.Bloco, error) {
	if InstanciaBlockchain == nil {
		return nil, nil
	}
	divisoes := make([]blockchain.DivisaoPagamento, 0, len(itinerario.Trechos))
	for _, tr := range itinerario.Trechos {
		divisoes = append(divisoes, blockchain.DivisaoPagamento{
			Empresa:   tr.Empresa,
			Motorista: tr.Motorista,
			Valor:     int64(tr.Preco * 100),
		})
	}
	return LiquidarPagamentoItinerario(strconv.Itoa(reservaID), divisoes)
}

// RegistrarEventoReputacaoNoLedger grava avaliacao, ausencia no embarque,
// cancelamento tardio ou denuncia na blockchain.
func RegistrarEventoReputacaoNoLedger(
	autor string,
	usuarioAlvo string,
	evento blockchain.TipoEventoReputacao,
	reservaID int,
	nota int,
	motivo string,
) (*blockchain.Bloco, error) {
	if InstanciaBlockchain == nil {
		return nil, fmt.Errorf("blockchain nao inicializada")
	}
	return RegistrarReputacao(autor, usuarioAlvo, evento, strconv.Itoa(reservaID), nota, motivo)
}

// PrazoPadraoMillis helper simples caso precise calcular prazo em milissegundos.
func PrazoPadraoMillis(d time.Duration) int64 {
	return time.Now().UTC().Add(d).UnixMilli()
}
