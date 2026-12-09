package servicos

import (
	"encoding/json"
	"fmt"
	"time"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/cliente_servidor"
	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/identidade"
)

// RegistrarChavePublicaTCP cadastra a chave publica enviada no login ou cadastro
// (preferindo prova de posse assinada quando presente) e bloqueia identidades revogadas.
func RegistrarChavePublicaTCP(payloadBruto []byte) error {
	if DiretorioIdentidades == nil {
		return nil
	}

	var env struct {
		ChavePublica *identidade.IdentidadePublica `json:"chave_publica"`
		ProvaDePosse *identidade.EnvelopeAssinado  `json:"prova_de_posse"`
	}
	if err := json.Unmarshal(payloadBruto, &env); err != nil {
		return nil
	}

	if env.ProvaDePosse != nil {
		tol := Config.ToleranciaAssinatura
		if tol <= 0 {
			tol = 2 * time.Minute
		}
		return DiretorioIdentidades.RegistrarComProva(env.ProvaDePosse, tol)
	}

	if env.ChavePublica == nil || env.ChavePublica.ChavePublica == "" {
		return nil
	}
	if atual, ok := DiretorioIdentidades.Buscar(env.ChavePublica.Tipo, env.ChavePublica.ID); ok {
		if atual.Revogada {
			return fmt.Errorf("identidade revogada para %s", env.ChavePublica.ID)
		}
		return nil
	}
	return DiretorioIdentidades.Registrar(*env.ChavePublica)
}

// VerificarAssinaturaTCP valida o campo "assinatura" de uma requisicao TCP
// usando VerificadorIdentidades e confere campos criticos contra o payload extraido.
func VerificarAssinaturaTCP(payloadBruto []byte, exigirAutenticacao bool) (string, error) {
	var bruto struct {
		Tipo       string                       `json:"tipo"`
		Login      string                       `json:"login"`
		Passageiro string                       `json:"passageiro"`
		Motorista  string                       `json:"motorista"`
		ReservaID  int                          `json:"reserva_id"`
		CaronaID   int                          `json:"carona_id"`
		Assinatura *identidade.EnvelopeAssinado `json:"assinatura"`
	}
	if err := json.Unmarshal(payloadBruto, &bruto); err != nil {
		return "", identidade.ErrEnvelopeInvalido
	}
	if bruto.Assinatura == nil {
		if !exigirAutenticacao {
			return "", nil
		}
		return "", identidade.ErrEnvelopeInvalido
	}
	if VerificadorIdentidades == nil {
		return bruto.Assinatura.Signatario, nil
	}

	var assinado struct {
		Tipo       string `json:"tipo"`
		Login      string `json:"login"`
		Passageiro string `json:"passageiro"`
		Motorista  string `json:"motorista"`
		ReservaID  int    `json:"reserva_id"`
		CaronaID   int    `json:"carona_id"`
	}
	if err := VerificadorIdentidades.VerificarEExtrair(bruto.Assinatura, &assinado); err != nil {
		return "", err
	}

	if (assinado.Tipo != "" && assinado.Tipo != bruto.Tipo) ||
		(assinado.Login != "" && assinado.Login != bruto.Login) ||
		(assinado.Passageiro != "" && assinado.Passageiro != bruto.Passageiro) ||
		(assinado.Motorista != "" && assinado.Motorista != bruto.Motorista) ||
		(assinado.ReservaID != 0 && assinado.ReservaID != bruto.ReservaID) ||
		(assinado.CaronaID != 0 && assinado.CaronaID != bruto.CaronaID) {
		return "", identidade.ErrEnvelopeInvalido
	}

	ator := bruto.Passageiro
	if ator == "" {
		ator = bruto.Motorista
	}
	if ator != "" && bruto.Assinatura.Signatario != ator {
		return "", fmt.Errorf("%w: signatario %q diverge do usuario %q",
			identidade.ErrSignatarioInesperado, bruto.Assinatura.Signatario, ator)
	}

	return bruto.Assinatura.Signatario, nil
}

// ProcessarGateTCP aplica o registro de chave publica no login/cadastro e exige
// assinatura Ed25519 valida nas demais operacoes do cliente.
func ProcessarGateTCP(tipoMensagem string, payloadBruto []byte) (string, error) {
	switch tipoMensagem {
	case cliente_servidor.TipoLoginReq, cliente_servidor.TipoCadastroReq, "login_req", "cadastro_req":
		if err := RegistrarChavePublicaTCP(payloadBruto); err != nil {
			return "", err
		}
		return "", nil
	default:
		return VerificarAssinaturaTCP(payloadBruto, true)
	}
}
