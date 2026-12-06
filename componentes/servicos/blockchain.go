package servicos

import (
	"encoding/json"
	"net/http"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
)

var InstanciaBlockchain *blockchain.Blockchain

// InicializarBlockchain carrega ou cria dados/blockchain.json e valida a cadeia.
func InicializarBlockchain() error {
	bc, err := blockchain.CarregarOuCriar(DiretorioDados, Config.Empresa, IdentidadeLocal, DiretorioIdentidades)
	if err != nil {
		return err
	}
	InstanciaBlockchain = bc
	return nil
}

// EmitirCreditos cria e confirma uma transacao de emissao de creditos para destinatario.
func EmitirCreditos(destinatario string, valor int64) (*blockchain.Bloco, error) {
	return RegistrarEventoBlockchain(blockchain.TxEmissao, Config.Empresa, destinatario, valor, nil)
}

// TransferirCreditos transfere valor (em centavos) entre duas contas, validando saldo e nonce.
func TransferirCreditos(remetente, destinatario string, valor int64, dados any) (*blockchain.Bloco, error) {
	return RegistrarEventoBlockchain(blockchain.TxPagamento, remetente, destinatario, valor, dados)
}

// RegistrarEventoBlockchain cria, assina e confirma uma transacao em um novo bloco.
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
	return InstanciaBlockchain.AdicionarBloco([]blockchain.Transacao{*tx}, Config.Empresa, IdentidadeLocal)
}

func RegistrarRotasBlockchain(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/blockchain", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
			return
		}
		if InstanciaBlockchain == nil {
			http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tamanho": InstanciaBlockchain.Tamanho(),
			"blocos":  InstanciaBlockchain.Snapshot(),
		})
	})
	mux.HandleFunc("/api/v1/blockchain/reputacao", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
			return
		}
		if InstanciaBlockchain == nil {
			http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		usuario := r.URL.Query().Get("usuario")
		if usuario != "" {
			_ = json.NewEncoder(w).Encode(InstanciaBlockchain.Reputacao(usuario))
			return
		}
		_ = json.NewEncoder(w).Encode(InstanciaBlockchain.Reputacoes())
	})

	mux.HandleFunc("/api/v1/blockchain/validar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
			return
		}
		if InstanciaBlockchain == nil {
			http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
			return
		}
		err := InstanciaBlockchain.ValidarCadeia(DiretorioIdentidades)
		resp := map[string]any{
			"valida":  err == nil,
			"tamanho": InstanciaBlockchain.Tamanho(),
		}
		if err != nil {
			resp["erro"] = err.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/v1/blockchain/saldo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
			return
		}
		if InstanciaBlockchain == nil {
			http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		conta := r.URL.Query().Get("conta")
		if conta != "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"conta": conta,
				"saldo": InstanciaBlockchain.Saldo(conta),
				"nonce": InstanciaBlockchain.Nonce(conta),
			})
			return
		}
		_ = json.NewEncoder(w).Encode(InstanciaBlockchain.Saldos())
	})
}

// BloquearPagamentoItinerario compromete os creditos do passageiro na confirmacao da reserva.
func BloquearPagamentoItinerario(passageiro, reservaID string, valorTotal int64, trechos any) (*blockchain.Bloco, error) {
	dados := blockchain.DadosBloqueioPagamento{
		ReservaID: reservaID,
		Trechos:   trechos,
	}
	return RegistrarEventoBlockchain(blockchain.TxBloqueioPagamento, passageiro, "escrow:"+reservaID, valorTotal, dados)
}

// LiquidarPagamentoItinerario libera o valor bloqueado e divide entre os motoristas (mesmo de empresas distintas).
func LiquidarPagamentoItinerario(reservaID string, divisoes []blockchain.DivisaoPagamento) (*blockchain.Bloco, error) {
	dados := blockchain.DadosLiquidacaoViagem{
		ReservaID: reservaID,
		Divisoes:  divisoes,
	}
	return RegistrarEventoBlockchain(blockchain.TxLiquidacaoViagem, Config.Empresa, "escrow:"+reservaID, 0, dados)
}

// CancelarReservaBlockchain aplica as regras de prazo, devolucao e retencao da reserva.
func CancelarReservaBlockchain(solicitante, reservaID, motivo string) (*blockchain.Bloco, error) {
	dados := blockchain.DadosCancelamentoReserva{
		ReservaID: reservaID,
		Motivo:    motivo,
	}
	return RegistrarEventoBlockchain(blockchain.TxCancelamento, solicitante, Config.Empresa, 0, dados)
}

// RegistrarReputacao grava avaliacao, ausencia, cancelamento tardio ou denuncia na blockchain.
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
