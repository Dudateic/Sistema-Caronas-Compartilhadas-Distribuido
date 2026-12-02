package identidade

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strconv"
)

// contextoAssinatura separa o dominio das assinaturas deste sistema, evitando
// que uma assinatura valida aqui seja reaproveitada em outro protocolo.
const contextoAssinatura = "VaiJunto/assinatura/v1\x00"

// EnvelopeAssinado carrega um payload JSON junto com a identidade de quem
// assinou, um timestamp e um nonce (anti-replay). A assinatura cobre todos os
// campos, nao apenas o payload.
type EnvelopeAssinado struct {
	Tipo       TipoEntidade    `json:"tipo"`
	Signatario string          `json:"signatario"`
	Timestamp  int64           `json:"timestamp"` // milissegundos Unix
	Nonce      string          `json:"nonce"`
	Payload    json.RawMessage `json:"payload"`
	Assinatura string          `json:"assinatura"` // base64
}

// bytesAssinados monta a mensagem exata que e assinada. Cada campo tem prefixo
// de tamanho, para que "ab"+"c" nunca seja confundido com "a"+"bc".
func bytesAssinados(tipo TipoEntidade, signatario string, ts int64, nonce string, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString(contextoAssinatura)
	for _, campo := range [][]byte{
		[]byte(tipo), []byte(signatario), []byte(strconv.FormatInt(ts, 10)), []byte(nonce), payload,
	} {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(campo)))
		b.Write(n[:])
		b.Write(campo)
	}
	return b.Bytes()
}

// compactar normaliza espacos do JSON, para que reformatar o envelope no
// caminho nao invalide a assinatura.
func compactar(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, ErrEnvelopeInvalido
	}
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		return nil, ErrEnvelopeInvalido
	}
	return out.Bytes(), nil
}

// verificarAssinatura confere somente a assinatura (sem janela de tempo,
// replay ou diretorio).
func verificarAssinatura(env *EnvelopeAssinado, pub ed25519.PublicKey) error {
	payload, err := compactar(env.Payload)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(env.Assinatura)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrAssinaturaInvalida
	}
	msg := bytesAssinados(env.Tipo, env.Signatario, env.Timestamp, env.Nonce, payload)
	if !ed25519.Verify(pub, msg, sig) {
		return ErrAssinaturaInvalida
	}
	return nil
}

// Decodificar le o payload em destino. So chame depois de Verificar.
func (e *EnvelopeAssinado) Decodificar(destino any) error {
	return json.Unmarshal(e.Payload, destino)
}

// VerificarAssinatura valida a assinatura criptografica do envelope usando a
// chave publica informada, sem aplicar janela de tempo nem anti-replay
// (ideal para revalidacao historica de blocos e transacoes na blockchain).
func (e *EnvelopeAssinado) VerificarAssinatura(pub ed25519.PublicKey) error {
	if e == nil {
		return ErrEnvelopeInvalido
	}
	return verificarAssinatura(e, pub)
}
