package servicos

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// ConfigConsorcio agrega as definições do nó local no consórcio
type ConfigConsorcio struct {
	Empresa              string
	Pares                map[string]string // Empresa -> URL REST (ex: "B" -> "http://empresa_b:8080")
	TTLBloqueio          time.Duration
	TimeoutPar           time.Duration
	ToleranciaAssinatura time.Duration
}

// Variáveis globais compartilhadas no pacote servicos
var (
	Config                 ConfigConsorcio
	DiretorioDados         = "dados"
	IdentidadeLocal        *identidade.Identidade
	DiretorioIdentidades   *identidade.Diretorio
	VerificadorIdentidades *identidade.Verificador
)

// InicializarIdentidade carrega ou cria a chave Ed25519 da empresa local,
// carrega o diretório de chaves públicas conhecidas e instancia o verificador.
func InicializarIdentidade() error {
	armazem := identidade.NovoArmazem(DiretorioDados)
	id, _, err := armazem.CarregarOuCriar(identidade.Empresa, Config.Empresa)
	if err != nil {
		return fmt.Errorf("falha ao carregar/criar identidade da empresa %s: %w", Config.Empresa, err)
	}

	dir, err := identidade.NovoDiretorio(DiretorioDados)
	if err != nil {
		return fmt.Errorf("falha ao abrir diretorio de identidades: %w", err)
	}
	if err := dir.Registrar(id.Publica()); err != nil {
		return fmt.Errorf("falha ao registrar identidade local no diretorio: %w", err)
	}

	tolerancia := Config.ToleranciaAssinatura
	if tolerancia <= 0 {
		tolerancia = 2 * time.Minute
	}

	IdentidadeLocal = id
	DiretorioIdentidades = dir
	VerificadorIdentidades = identidade.NovoVerificador(dir, tolerancia)
	return nil
}

// SincronizarIdentidadesPares consulta GET /api/v1/identidade nas parceiras
// e registra as chaves públicas no diretório local (confiança no primeiro uso).
func SincronizarIdentidadesPares(pares map[string]string) {
	if DiretorioIdentidades == nil || len(pares) == 0 {
		return
	}
	timeout := Config.TimeoutPar
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	cliente := &http.Client{Timeout: timeout}

	for _, urlBase := range pares {
		urlAlvo := strings.TrimRight(urlBase, "/") + "/api/v1/identidade"
		resp, err := cliente.Get(urlAlvo)
		if err != nil {
			continue
		}
		var pub identidade.IdentidadePublica
		if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&pub) == nil {
			_ = DiretorioIdentidades.Registrar(pub)
		}
		_ = resp.Body.Close()
	}
}

// ParsePares converte a string de parceiras "B=http://host:8080,C=http://host:8080" em map
func ParsePares(texto string) (map[string]string, error) {
	pares := make(map[string]string)
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return pares, nil
	}

	entradas := strings.Split(texto, ",")
	for _, entrada := range entradas {
		entrada = strings.TrimSpace(entrada)
		if entrada == "" {
			continue
		}
		partes := strings.SplitN(entrada, "=", 2)
		if len(partes) != 2 {
			return nil, fmt.Errorf("formato invalido de parceira (esperado NOME=URL): %q", entrada)
		}
		nome := strings.TrimSpace(partes[0])
		url := strings.TrimRight(strings.TrimSpace(partes[1]), "/")
		if nome == "" || url == "" {
			return nil, fmt.Errorf("nome ou URL vazios na definicao de par: %q", entrada)
		}
		pares[nome] = url
	}

	return pares, nil
}
