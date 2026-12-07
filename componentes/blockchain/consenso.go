package blockchain

import (
	"fmt"
	"sort"
	"sync"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// RedePermissionada define o conjunto de empresas validadoras autorizadas no consorcio.
type RedePermissionada struct {
	validadores map[string]bool
	lista       []string
}

func NovaRedePermissionada(empresas []string) *RedePermissionada {
	m := make(map[string]bool, len(empresas))
	var lista []string
	for _, e := range empresas {
		if e != "" && !m[e] {
			m[e] = true
			lista = append(lista, e)
		}
	}
	sort.Strings(lista)
	return &RedePermissionada{validadores: m, lista: lista}
}

func (r *RedePermissionada) EhValidador(empresa string) bool { return r.validadores[empresa] }
func (r *RedePermissionada) Total() int                      { return len(r.lista) }
func (r *RedePermissionada) Quorum() int                     { return (len(r.lista) / 2) + 1 }
func (r *RedePermissionada) FalhasToleradas() int            { return (len(r.lista) - 1) / 2 }
func (r *RedePermissionada) Validadores() []string {
	copia := make([]string, len(r.lista))
	copy(copia, r.lista)
	return copia
}

// VotoBloco e o aceite criptografado (Ed25519) de um validador para um bloco proposto.
type VotoBloco struct {
	Indice     uint64                       `json:"indice"`
	HashBloco  string                       `json:"hash_bloco"`
	Validador  string                       `json:"validador"`
	Assinatura *identidade.EnvelopeAssinado `json:"assinatura"`
}

// BlocoConfirmado carrega o bloco e o certificado de quorum (votos assinados).
type BlocoConfirmado struct {
	Bloco *Bloco      `json:"bloco"`
	Votos []VotoBloco `json:"votos"`
}

// ConsensoPoA coordena propostas, votacao e confirmacao com quorum na rede permissionada.
type ConsensoPoA struct {
	mu            sync.Mutex
	noID          string
	ident         *identidade.Identidade
	dir           *identidade.Diretorio
	bc            *Blockchain
	rede          *RedePermissionada
	votosEmitidos map[uint64]string // indice -> hash votado (impede forks)
}

func NovoConsensoPoA(noID string, ident *identidade.Identidade, dir *identidade.Diretorio, bc *Blockchain, rede *RedePermissionada) *ConsensoPoA {
	return &ConsensoPoA{
		noID:          noID,
		ident:         ident,
		dir:           dir,
		bc:            bc,
		rede:          rede,
		votosEmitidos: make(map[uint64]string),
	}
}

// ReceberProposta valida o bloco proposto e, se integro e sem conflito de indice,
// retorna um voto assinado pela identidade deste validador.
func (c *ConsensoPoA) ReceberProposta(b *Bloco) (*VotoBloco, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.rede.EhValidador(c.noID) || !c.rede.EhValidador(b.Proponente) {
		return nil, ErrValidadorNaoAutorizado
	}

	ultimo := c.bc.UltimoBloco()
	if err := b.Validar(ultimo, c.dir); err != nil {
		return nil, err
	}

	// Simula o bloco no estado sem aplicar ainda (rejeita gasto duplo / saldo insuficiente)
	c.bc.mu.RLock()
	simulado := c.bc.estado.Clonar()
	c.bc.mu.RUnlock()
	if err := simulado.AplicarBloco(b); err != nil {
		return nil, err
	}

	// Garante voto unico por indice (evita fork)
	if hashVotado, jaVotou := c.votosEmitidos[b.Indice]; jaVotou && hashVotado != b.Hash {
		return nil, fmt.Errorf("%w: indice %d ja votado para %s", ErrVotoDuplo, b.Indice, hashVotado)
	}

	env, err := c.ident.Assinar(map[string]any{"indice": b.Indice, "hash_bloco": b.Hash})
	if err != nil {
		return nil, err
	}
	c.votosEmitidos[b.Indice] = b.Hash

	return &VotoBloco{
		Indice:     b.Indice,
		HashBloco:  b.Hash,
		Validador:  c.noID,
		Assinatura: env,
	}, nil
}

// ValidarQuorum verifica se existem votos distintos e criptograficamente validos
// de pelo menos Quorum() validadores autorizados para o bloco.
func (c *ConsensoPoA) ValidarQuorum(conf BlocoConfirmado) error {
	if conf.Bloco == nil {
		return ErrGenesisInvalido
	}
	if !c.rede.EhValidador(conf.Bloco.Proponente) {
		return ErrValidadorNaoAutorizado
	}

	vistos := make(map[string]bool)
	for _, v := range conf.Votos {
		if !c.rede.EhValidador(v.Validador) || vistos[v.Validador] {
			continue
		}
		if v.Indice != conf.Bloco.Indice || v.HashBloco != conf.Bloco.Hash || v.Assinatura == nil {
			continue
		}
		if v.Assinatura.Tipo != identidade.Empresa || v.Assinatura.Signatario != v.Validador {
			continue
		}
		info, ok := c.dir.Buscar(identidade.Empresa, v.Validador)
		if !ok {
			continue
		}
		pub, err := identidade.ParsePublicaPEM([]byte(info.ChavePublica))
		if err != nil || v.Assinatura.VerificarAssinatura(pub) != nil {
			continue
		}
		vistos[v.Validador] = true
	}

	if len(vistos) < c.rede.Quorum() {
		return fmt.Errorf("%w: obtidos %d votos, minimo %d", ErrQuorumInsuficiente, len(vistos), c.rede.Quorum())
	}
	return nil
}

// ReceberCommit valida o certificado de quorum e grava o bloco na cadeia local.
func (c *ConsensoPoA) ReceberCommit(conf BlocoConfirmado) error {
	if err := c.ValidarQuorum(conf); err != nil {
		return err
	}
	return c.bc.AnexarBlocoValidado(conf.Bloco, c.dir)
}

// ProporEConfirmar cria um bloco, coleta votos dos validadores disponiveis e,
// atingindo o quorum, confirma localmente e propaga o commit para os pares.
func (c *ConsensoPoA) ProporEConfirmar(
	txs []Transacao,
	enviarProposta func(validador string, b *Bloco) (*VotoBloco, error),
	propagarCommit func(validador string, conf BlocoConfirmado),
) (*BlocoConfirmado, error) {
	if !c.rede.EhValidador(c.noID) {
		return nil, ErrValidadorNaoAutorizado
	}

	anterior := c.bc.UltimoBloco()
	bloco, err := NovoBloco(anterior, txs, c.noID)
	if err != nil {
		return nil, err
	}
	if err := bloco.Assinar(c.ident); err != nil {
		return nil, err
	}

	// Voto local do proprio proponente
	votoLocal, err := c.ReceberProposta(bloco)
	if err != nil {
		return nil, err
	}
	votos := []VotoBloco{*votoLocal}

	// Coleta votos dos demais validadores (nos caidos sao ignorados se o quorum for atingido)
	for _, val := range c.rede.Validadores() {
		if val == c.noID {
			continue
		}
		voto, err := enviarProposta(val, bloco)
		if err == nil && voto != nil {
			votos = append(votos, *voto)
		}
	}

	conf := BlocoConfirmado{Bloco: bloco, Votos: votos}
	if err := c.ReceberCommit(conf); err != nil {
		return nil, err
	}

	// Propaga o bloco confirmado aos pares disponiveis
	if propagarCommit != nil {
		for _, val := range c.rede.Validadores() {
			if val != c.noID {
				propagarCommit(val, conf)
			}
		}
	}
	return &conf, nil
}
