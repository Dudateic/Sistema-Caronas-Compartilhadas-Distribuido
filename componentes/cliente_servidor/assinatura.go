package cliente_servidor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// CarregarIdentidadeCliente carrega ou cria o par de chaves Ed25519 localmente
// no diretorio do usuario (ex.: ~/.vaijunto/chaves) sem nunca expor a chave privada.
func CarregarIdentidadeCliente(dirBase string, tipo identidade.TipoEntidade, login string) (*identidade.Identidade, bool, error) {
	if dirBase == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			dirBase = "."
		} else {
			dirBase = filepath.Join(home, ".vaijunto")
		}
	}
	armazem := identidade.NovoArmazem(dirBase)
	return armazem.CarregarOuCriar(tipo, login)
}

// AssinarOperacao envolve qualquer operacao do cliente em um EnvelopeAssinado (Ed25519)
// com timestamp e nonce anti-replay, pronto para envio TCP ou HTTP.
func AssinarOperacao(id *identidade.Identidade, operacao any) ([]byte, error) {
	if id == nil {
		return nil, fmt.Errorf("identidade local nao inicializada")
	}
	env, err := id.Assinar(operacao)
	if err != nil {
		return nil, err
	}
	return json.Marshal(env)
}

// VerificarOperacaoCliente valida no servidor a assinatura Ed25519, janela de tempo,
// anti-replay e tipo esperado (Passageiro ou Motorista) antes de executar a acao.
func VerificarOperacaoCliente(
	verif *identidade.Verificador,
	payloadBruto []byte,
	tipoEsperado identidade.TipoEntidade,
	destino any,
) (string, error) {
	if verif == nil {
		return "", fmt.Errorf("verificador de identidades nao inicializado")
	}
	var env identidade.EnvelopeAssinado
	if err := json.Unmarshal(payloadBruto, &env); err != nil {
		return "", identidade.ErrEnvelopeInvalido
	}
	if env.Tipo != tipoEsperado {
		return "", identidade.ErrSignatarioInesperado
	}
	if err := verif.VerificarEExtrair(&env, destino); err != nil {
		return "", err
	}
	return env.Signatario, nil
}
