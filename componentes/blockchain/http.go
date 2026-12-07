package blockchain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// HandlersHTTP expoe as rotas REST da blockchain e do consenso PoA para um no.
type HandlersHTTP struct {
	BC       *Blockchain
	Consenso *ConsensoPoA
	Dir      *identidade.Diretorio
	Verif    *identidade.Verificador
}

func NovoHandlersHTTP(bc *Blockchain, consenso *ConsensoPoA, dir *identidade.Diretorio, verif *identidade.Verificador) *HandlersHTTP {
	return &HandlersHTTP{BC: bc, Consenso: consenso, Dir: dir, Verif: verif}
}

func (h *HandlersHTTP) RegistrarRotas(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/blockchain", h.handleListar)
	mux.HandleFunc("/api/v1/blockchain/validar", h.handleValidar)
	mux.HandleFunc("/api/v1/blockchain/saldo", h.handleSaldo)
	mux.HandleFunc("/api/v1/blockchain/reputacao", h.handleReputacao)
	mux.HandleFunc("/api/v1/blockchain/proposta", h.handleProposta)
	mux.HandleFunc("/api/v1/blockchain/commit", h.handleCommit)
}

func (h *HandlersHTTP) decodificarPost(r *http.Request, destino any) (int, error) {
	if h.Verif == nil {
		if err := json.NewDecoder(r.Body).Decode(destino); err != nil {
			return http.StatusBadRequest, err
		}
		return http.StatusOK, nil
	}
	var env identidade.EnvelopeAssinado
	if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
		return http.StatusBadRequest, err
	}
	if env.Tipo != identidade.Empresa {
		return http.StatusUnauthorized, identidade.ErrSignatarioInesperado
	}
	if err := h.Verif.VerificarEExtrair(&env, destino); err != nil {
		if errors.Is(err, identidade.ErrEnvelopeInvalido) {
			return http.StatusBadRequest, err
		}
		return http.StatusUnauthorized, err
	}
	return http.StatusOK, nil
}

func (h *HandlersHTTP) handleListar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		return
	}
	if h.BC == nil {
		http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"tamanho": h.BC.Tamanho(),
		"blocos":  h.BC.Snapshot(),
	})
}

func (h *HandlersHTTP) handleValidar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		return
	}
	if h.BC == nil {
		http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
		return
	}
	err := h.BC.ValidarCadeia(h.Dir)
	resp := map[string]any{"valida": err == nil, "tamanho": h.BC.Tamanho()}
	if err != nil {
		resp["erro"] = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *HandlersHTTP) handleSaldo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		return
	}
	if h.BC == nil {
		http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if conta := r.URL.Query().Get("conta"); conta != "" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"conta": conta,
			"saldo": h.BC.Saldo(conta),
			"nonce": h.BC.Nonce(conta),
		})
		return
	}
	_ = json.NewEncoder(w).Encode(h.BC.Saldos())
}

func (h *HandlersHTTP) handleReputacao(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		return
	}
	if h.BC == nil {
		http.Error(w, "blockchain nao inicializada", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if usuario := r.URL.Query().Get("usuario"); usuario != "" {
		_ = json.NewEncoder(w).Encode(h.BC.Reputacao(usuario))
		return
	}
	_ = json.NewEncoder(w).Encode(h.BC.Reputacoes())
}

// POST /api/v1/blockchain/proposta
func (h *HandlersHTTP) handleProposta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		return
	}
	if h.Consenso == nil {
		http.Error(w, "consenso nao inicializado", http.StatusServiceUnavailable)
		return
	}
	var bloco Bloco
	if status, err := h.decodificarPost(r, &bloco); err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	voto, err := h.Consenso.ReceberProposta(&bloco)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(voto)
}

// POST /api/v1/blockchain/commit
func (h *HandlersHTTP) handleCommit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		return
	}
	if h.Consenso == nil {
		http.Error(w, "consenso nao inicializado", http.StatusServiceUnavailable)
		return
	}
	var conf BlocoConfirmado
	if status, err := h.decodificarPost(r, &conf); err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	if err := h.Consenso.ReceberCommit(conf); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"sucesso": true, "indice": conf.Bloco.Indice})
}

// ClienteConsensoHTTP envia propostas, commits e faz sincronizacao automatica via REST.
type ClienteConsensoHTTP struct {
	httpClient *http.Client
	ident      *identidade.Identidade
	pares      map[string]string

	mu         sync.RWMutex
	rejeitados map[string]string // empresa -> motivo da rejeicao por adulteracao
}

func NovoClienteConsensoHTTP(ident *identidade.Identidade, pares map[string]string, timeout time.Duration) *ClienteConsensoHTTP {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &ClienteConsensoHTTP{
		httpClient: &http.Client{Timeout: timeout},
		ident:      ident,
		pares:      pares,
		rejeitados: make(map[string]string),
	}
}

// EhRejeitado informa se um par foi colocado em quarentena por propagar historico adulterado.
func (c *ClienteConsensoHTTP) EhRejeitado(par string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	motivo, ok := c.rejeitados[par]
	return motivo, ok
}

// Rejeitados retorna uma copia dos nos rejeitados e seus motivos.
func (c *ClienteConsensoHTTP) Rejeitados() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	copia := make(map[string]string, len(c.rejeitados))
	for k, v := range c.rejeitados {
		copia[k] = v
	}
	return copia
}

func (c *ClienteConsensoHTTP) marcarRejeitado(par, motivo string, dir *identidade.Diretorio) {
	c.mu.Lock()
	c.rejeitados[par] = motivo
	c.mu.Unlock()
	// Revoga a chave do no malicioso no diretorio local para bloquear futuras propostas/commits
	if dir != nil {
		_ = dir.Revogar(identidade.Empresa, par)
	}
}

func (c *ClienteConsensoHTTP) serializar(payload any) ([]byte, error) {
	if c.ident != nil {
		env, err := c.ident.Assinar(payload)
		if err != nil {
			return nil, err
		}
		return json.Marshal(env)
	}
	return json.Marshal(payload)
}

func (c *ClienteConsensoHTTP) EnviarProposta(validador string, b *Bloco) (*VotoBloco, error) {
	if motivo, rej := c.EhRejeitado(validador); rej {
		return nil, fmt.Errorf("validador %s rejeitado: %s", validador, motivo)
	}
	urlBase, ok := c.pares[validador]
	if !ok {
		return nil, fmt.Errorf("validador %s sem URL configurada", validador)
	}
	corpo, err := c.serializar(b)
	if err != nil {
		return nil, err
	}
	urlAlvo := strings.TrimRight(urlBase, "/") + "/api/v1/blockchain/proposta"
	resp, err := c.httpClient.Post(urlAlvo, "application/json", bytes.NewReader(corpo))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("validador %s rejeitou proposta (HTTP %d)", validador, resp.StatusCode)
	}
	var voto VotoBloco
	if err := json.NewDecoder(resp.Body).Decode(&voto); err != nil {
		return nil, err
	}
	return &voto, nil
}

func (c *ClienteConsensoHTTP) PropagarCommit(validador string, conf BlocoConfirmado) {
	if _, rej := c.EhRejeitado(validador); rej {
		return
	}
	urlBase, ok := c.pares[validador]
	if !ok {
		return
	}
	corpo, err := c.serializar(conf)
	if err != nil {
		return
	}
	urlAlvo := strings.TrimRight(urlBase, "/") + "/api/v1/blockchain/commit"
	resp, err := c.httpClient.Post(urlAlvo, "application/json", bytes.NewReader(corpo))
	if err == nil {
		_ = resp.Body.Close()
	}
}

// SincronizarComPares consulta GET /api/v1/blockchain nos pares ativos.
//   - Se um par entregar uma cadeia maior e valida, adota automaticamente (catch-up).
//   - Se um par tentar propagar historico adulterado, rejeita a cadeia, coloca o par
//     em quarentena e revoga sua identidade no diretorio local.
func (c *ClienteConsensoHTTP) SincronizarComPares(bc *Blockchain, dir *identidade.Diretorio) bool {
	if bc == nil {
		return false
	}
	atualizouAlguma := false
	for parNome, urlBase := range c.pares {
		if _, rej := c.EhRejeitado(parNome); rej {
			continue
		}
		urlAlvo := strings.TrimRight(urlBase, "/") + "/api/v1/blockchain"
		resp, err := c.httpClient.Get(urlAlvo)
		if err != nil {
			continue
		}
		var payload struct {
			Blocos []*Bloco `json:"blocos"`
		}
		if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&payload) == nil {
			ok, errVal := bc.SubstituirSeMaiorEValida(payload.Blocos, dir)
			if errVal != nil {
				// Historico adulterado detectado: rejeita e coloca o no em quarentena
				c.marcarRejeitado(parNome, errVal.Error(), dir)
			} else if ok {
				atualizouAlguma = true
			}
		}
		_ = resp.Body.Close()
	}
	return atualizouAlguma
}

// IniciarSincronizacaoAutomatica mantem uma rotina periodica de recuperacao (catch-up)
// e vigilancia contra historicos adulterados ate que ctx seja cancelado.
func (c *ClienteConsensoHTTP) IniciarSincronizacaoAutomatica(ctx context.Context, bc *Blockchain, dir *identidade.Diretorio, intervalo time.Duration) {
	if intervalo <= 0 {
		intervalo = 5 * time.Second
	}
	go func() {
		ticker := time.NewTicker(intervalo)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.SincronizarComPares(bc, dir)
			}
		}
	}()
}
