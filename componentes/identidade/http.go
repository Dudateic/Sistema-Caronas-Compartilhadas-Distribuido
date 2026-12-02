package identidade

import (
	"encoding/json"
	"net/http"
)

// HandlerIdentidade responde GET com a identidade publica deste no (chave
// publica e impressao). Sugestao de rota: GET /api/v1/identidade. A chave
// obtida assim e "confiar no primeiro uso": confira a Impressao por outro
// canal antes de registrar uma empresa parceira.
func HandlerIdentidade(id *Identidade) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(id.Publica())
	}
}
