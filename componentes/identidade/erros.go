package identidade

import "errors"

var (
	ErrTipoInvalido           = errors.New("identidade: tipo de entidade invalido")
	ErrIDInvalido             = errors.New("identidade: id invalido (1 a 128 bytes, UTF-8)")
	ErrPEMInvalido            = errors.New("identidade: PEM invalido")
	ErrChaveNaoEd25519        = errors.New("identidade: a chave nao e Ed25519")
	ErrChaveNaoEncontrada     = errors.New("identidade: chave nao encontrada no armazem")
	ErrChaveDivergente        = errors.New("identidade: ja existe outra chave publica registrada para esta identidade")
	ErrSignatarioDesconhecido = errors.New("identidade: signatario nao registrado")
	ErrIdentidadeRevogada     = errors.New("identidade: identidade revogada")
	ErrEnvelopeInvalido       = errors.New("identidade: envelope malformado")
	ErrAssinaturaInvalida     = errors.New("identidade: assinatura invalida")
	ErrTimestampForaDaJanela  = errors.New("identidade: timestamp fora da janela de tolerancia")
	ErrReplay                 = errors.New("identidade: envelope repetido (replay)")
	ErrSignatarioInesperado   = errors.New("identidade: signatario diferente do esperado")
)
