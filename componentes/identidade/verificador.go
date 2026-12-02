package identidade

import (
	"sync"
	"time"
)

// Verificador valida envelopes recebidos: assinatura, signatario registrado e
// nao revogado, janela de tempo e protecao contra replay.
type Verificador struct {
	dir        *Diretorio
	tolerancia time.Duration
	agora      func() time.Time

	mu            sync.Mutex
	vistos        map[string]time.Time // tipo/signatario/nonce -> quando pode ser esquecido
	ultimaLimpeza time.Time
}

// NovoVerificador cria um verificador. tolerancia e a diferenca maxima aceita
// entre o relogio de quem assina e o local (ex.: 2 minutos).
func NovoVerificador(dir *Diretorio, tolerancia time.Duration) *Verificador {
	return &Verificador{
		dir: dir, tolerancia: tolerancia, agora: time.Now,
		vistos: map[string]time.Time{},
	}
}

// Verificar confere o envelope por completo. Cada envelope so e aceito uma vez.
func (v *Verificador) Verificar(env *EnvelopeAssinado) error {
	if env == nil || !env.Tipo.Valido() || env.Signatario == "" || env.Nonce == "" {
		return ErrEnvelopeInvalido
	}
	pub, revogada, err := v.dir.chave(env.Tipo, env.Signatario)
	if err != nil {
		return err
	}
	if revogada {
		return ErrIdentidadeRevogada
	}
	agora := v.agora()
	if !dentroDaJanela(agora, env.Timestamp, v.tolerancia) {
		return ErrTimestampForaDaJanela
	}
	if err := verificarAssinatura(env, pub); err != nil {
		return err
	}
	// So registra o nonce depois da assinatura valida, para que lixo enviado
	// por terceiros nao ocupe memoria nem "queime" nonces legitimos.
	return v.registrarNonce(env, agora)
}

// VerificarPara verifica e exige que o signatario seja exatamente (tipo, id).
// Use quando a acao pertence a alguem especifico (ex.: reserva do passageiro X).
func (v *Verificador) VerificarPara(env *EnvelopeAssinado, tipo TipoEntidade, id string) error {
	if env == nil {
		return ErrEnvelopeInvalido
	}
	if env.Tipo != tipo || env.Signatario != id {
		return ErrSignatarioInesperado
	}
	return v.Verificar(env)
}

// VerificarEExtrair verifica o envelope e decodifica o payload em destino.
func (v *Verificador) VerificarEExtrair(env *EnvelopeAssinado, destino any) error {
	if err := v.Verificar(env); err != nil {
		return err
	}
	return env.Decodificar(destino)
}

func (v *Verificador) registrarNonce(env *EnvelopeAssinado, agora time.Time) error {
	chave := string(env.Tipo) + "/" + env.Signatario + "/" + env.Nonce
	// Um envelope e aceitavel de (agora - tol) a (agora + tol); guarda o nonce
	// pelo dobro da tolerancia para cobrir toda a janela.
	retencao := 2 * v.tolerancia

	v.mu.Lock()
	defer v.mu.Unlock()
	if agora.Sub(v.ultimaLimpeza) > v.tolerancia {
		for k, exp := range v.vistos {
			if agora.After(exp) {
				delete(v.vistos, k)
			}
		}
		v.ultimaLimpeza = agora
	}
	if exp, ok := v.vistos[chave]; ok && !agora.After(exp) {
		return ErrReplay
	}
	v.vistos[chave] = agora.Add(retencao)
	return nil
}
