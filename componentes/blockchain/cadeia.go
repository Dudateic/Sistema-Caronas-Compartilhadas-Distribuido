package blockchain

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// Blockchain mantem a sequencia encadeada de blocos confirmados e o estado monetario.
type Blockchain struct {
	mu      sync.RWMutex
	blocos  []*Bloco
	estado  *Estado
	caminho string // vazio = apenas em memoria
}

// NovaBlockchain inicializa a cadeia em memoria com o bloco genesis.
func NovaBlockchain(proponenteGenesis string) *Blockchain {
	return &Blockchain{
		blocos: []*Bloco{NovoBlocoGenesis(proponenteGenesis)},
		estado: NovoEstado(),
	}
}

// CarregarOuCriar abre dados/blockchain.json (validando cadeia e reconstruindo saldos)
// ou cria uma nova cadeia com bloco genesis e salva em disco.
func CarregarOuCriar(diretorioDados, proponente string, id *identidade.Identidade, dir *identidade.Diretorio) (*Blockchain, error) {
	caminho := filepath.Join(diretorioDados, "blockchain.json")
	conteudo, err := os.ReadFile(caminho)
	if err == nil && len(conteudo) > 0 {
		var blocos []*Bloco
		if err := json.Unmarshal(conteudo, &blocos); err != nil {
			return nil, err
		}
		bc := &Blockchain{blocos: blocos, estado: NovoEstado(), caminho: caminho}
		if err := bc.ValidarCadeia(dir); err != nil {
			return nil, err
		}
		est, err := ReconstruirEstado(blocos)
		if err != nil {
			return nil, err
		}
		bc.estado = est
		return bc, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	genesis := NovoBlocoGenesis(proponente)
	if id != nil {
		if err := genesis.Assinar(id); err != nil {
			return nil, err
		}
	}
	bc := &Blockchain{
		blocos:  []*Bloco{genesis},
		estado:  NovoEstado(),
		caminho: caminho,
	}
	if err := bc.salvar(); err != nil {
		return nil, err
	}
	return bc, nil
}

// AdicionarBloco cria, assina (se id != nil), valida regras de saldo/gasto duplo
// atomicamente e anexa o novo bloco.
func (bc *Blockchain) AdicionarBloco(transacoes []Transacao, proponente string, id *identidade.Identidade) (*Bloco, error) {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	if len(bc.blocos) == 0 {
		return nil, ErrCadeiaVazia
	}

	anterior := bc.blocos[len(bc.blocos)-1]
	novo, err := NovoBloco(anterior, transacoes, proponente)
	if err != nil {
		return nil, err
	}
	if id != nil {
		if err := novo.Assinar(id); err != nil {
			return nil, err
		}
	}
	if err := novo.Validar(anterior, nil); err != nil {
		return nil, err
	}

	// Simula e aplica no estado antes de confirmar; bloqueia saldo insuficiente e gasto duplo.
	estadoAnterior := bc.estado.Clonar()
	if err := bc.estado.AplicarBloco(novo); err != nil {
		return nil, err
	}

	bc.blocos = append(bc.blocos, novo)
	if err := bc.salvar(); err != nil {
		bc.blocos = bc.blocos[:len(bc.blocos)-1]
		bc.estado = estadoAnterior
		return nil, err
	}
	return novo, nil
}

// ValidarCadeia percorre do genesis ate a ponta, validando hashes, raizes,
// encadeamento, assinaturas (quando dir != nil) e consistencia de saldos/nonces.
func (bc *Blockchain) ValidarCadeia(dir *identidade.Diretorio) error {
	bc.mu.RLock()
	defer bc.mu.RUnlock()

	if len(bc.blocos) == 0 {
		return ErrCadeiaVazia
	}

	if err := bc.blocos[0].Validar(nil, dir); err != nil {
		return err
	}

	for i := 1; i < len(bc.blocos); i++ {
		if err := bc.blocos[i].Validar(bc.blocos[i-1], dir); err != nil {
			return err
		}
	}

	_, err := ReconstruirEstado(bc.blocos)
	return err
}

func (bc *Blockchain) Saldo(endereco string) int64 {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.Saldo(endereco)
}

func (bc *Blockchain) Nonce(endereco string) uint64 {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.Nonce(endereco)
}

func (bc *Blockchain) ProximoNonce(endereco string) uint64 {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.ProximoNonce(endereco)
}

func (bc *Blockchain) Saldos() map[string]Conta {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.Snapshot()
}

func (bc *Blockchain) Tamanho() int {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return len(bc.blocos)
}

func (bc *Blockchain) UltimoBloco() *Bloco {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if len(bc.blocos) == 0 {
		return nil
	}
	return bc.blocos[len(bc.blocos)-1]
}

func (bc *Blockchain) ObterBloco(indice uint64) (*Bloco, bool) {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if int(indice) >= len(bc.blocos) {
		return nil, false
	}
	return bc.blocos[indice], true
}

func (bc *Blockchain) Snapshot() []*Bloco {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	copia := make([]*Bloco, len(bc.blocos))
	copy(copia, bc.blocos)
	return copia
}

func (bc *Blockchain) salvar() error {
	if bc.caminho == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(bc.caminho), 0o755); err != nil {
		return err
	}
	dados, err := json.MarshalIndent(bc.blocos, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(bc.caminho), ".bc-tmp-*")
	if err != nil {
		return err
	}
	nomeTmp := tmp.Name()
	if _, err := tmp.Write(dados); err != nil {
		_ = tmp.Close()
		_ = os.Remove(nomeTmp)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(nomeTmp)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(nomeTmp)
		return err
	}
	return os.Rename(nomeTmp, bc.caminho)
}

func (bc *Blockchain) Bloqueio(reservaID string) (BloqueioPagamento, bool) {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.Bloqueio(reservaID)
}

func (bc *Blockchain) Bloqueios() map[string]BloqueioPagamento {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.SnapshotBloqueios()
}

func (bc *Blockchain) Reputacao(usuario string) ReputacaoUsuario {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.Reputacao(usuario)
}

func (bc *Blockchain) Reputacoes() map[string]ReputacaoUsuario {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.estado.SnapshotReputacoes()
}

// AnexarBlocoValidado valida um bloco vindo de outro proponente (hash, elo,
// assinatura e regras de estado) e o anexa de forma idempotente se ainda nao estiver na cadeia.
func (bc *Blockchain) AnexarBlocoValidado(b *Bloco, dir *identidade.Diretorio) error {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	if len(bc.blocos) == 0 {
		return ErrCadeiaVazia
	}
	// Idempotencia: bloco ja confirmado com o mesmo hash
	if int(b.Indice) < len(bc.blocos) {
		if bc.blocos[b.Indice].Hash == b.Hash {
			return nil
		}
		return ErrIndiceInvalido
	}

	anterior := bc.blocos[len(bc.blocos)-1]
	if err := b.Validar(anterior, dir); err != nil {
		return err
	}

	estadoAnterior := bc.estado.Clonar()
	if err := bc.estado.AplicarBloco(b); err != nil {
		return err
	}

	bc.blocos = append(bc.blocos, b)
	if err := bc.salvar(); err != nil {
		bc.blocos = bc.blocos[:len(bc.blocos)-1]
		bc.estado = estadoAnterior
		return err
	}
	return nil
}

// SubstituirSeMaiorEValida sincroniza a cadeia local com uma cadeia remota mais longa
// apos validar todos os blocos, assinaturas e reconstruir o estado (catch-up apos falha).
func (bc *Blockchain) SubstituirSeMaiorEValida(remotos []*Bloco, dir *identidade.Diretorio) (bool, error) {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	if len(remotos) <= len(bc.blocos) {
		return false, nil
	}

	temp := &Blockchain{blocos: remotos, estado: NovoEstado()}
	if err := temp.ValidarCadeia(dir); err != nil {
		return false, err
	}
	est, err := ReconstruirEstado(remotos)
	if err != nil {
		return false, err
	}

	bc.blocos = remotos
	bc.estado = est
	if err := bc.salvar(); err != nil {
		return false, err
	}
	return true, nil
}
