package blockchain

import "errors"

var (
	ErrCadeiaVazia            = errors.New("blockchain: cadeia vazia")
	ErrGenesisInvalido        = errors.New("blockchain: bloco genesis invalido")
	ErrIndiceInvalido         = errors.New("blockchain: indice fora de sequencia")
	ErrHashAnteriorInvalido   = errors.New("blockchain: hash do bloco anterior nao confere")
	ErrHashBlocoInvalido      = errors.New("blockchain: hash do bloco adulterado")
	ErrRaizTransacoesInvalida = errors.New("blockchain: raiz das transacoes adulterada")
	ErrTransacaoInvalida      = errors.New("blockchain: transacao invalida")
	ErrHashTransacaoInvalido  = errors.New("blockchain: hash da transacao adulterado")
	ErrAssinaturaAusente      = errors.New("blockchain: assinatura obrigatoria ausente")
	ErrAssinaturaInvalida     = errors.New("blockchain: assinatura digital invalida")
	ErrValorInvalido          = errors.New("blockchain: valor deve ser maior que zero")
	ErrDestinatarioInvalido   = errors.New("blockchain: destinatario invalido")
	ErrSaldoInsuficiente      = errors.New("blockchain: saldo insuficiente")
	ErrNonceInvalido          = errors.New("blockchain: nonce fora de sequencia")
	ErrGastoDuplo             = errors.New("blockchain: tentativa de gasto duplo detectada")
	ErrReservaInvalida        = errors.New("blockchain: reserva_id obrigatorio")
	ErrBloqueioJaExiste       = errors.New("blockchain: ja existe pagamento bloqueado para esta reserva")
	ErrBloqueioNaoEncontrado  = errors.New("blockchain: pagamento bloqueado nao encontrado")
	ErrBloqueioJaLiquidado    = errors.New("blockchain: pagamento ja foi liquidado")
	ErrDivisaoInvalida        = errors.New("blockchain: divisao de pagamento invalida ou soma divergente")
	ErrBloqueioJaCancelado    = errors.New("blockchain: pagamento ja foi cancelado")
	ErrPercentualInvalido     = errors.New("blockchain: percentual de retencao deve estar entre 0 e 100")
)
