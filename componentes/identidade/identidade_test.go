package identidade

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type pedido struct {
	CaronaID int    `json:"carona_id"`
	Origem   string `json:"origem"`
}

// cenario cria um verificador com relogio controlavel e o passageiro "ana" registrado.
func cenario(t *testing.T) (*Identidade, *Diretorio, *Verificador, *time.Time) {
	t.Helper()
	ana, err := NovaIdentidade(Passageiro, "ana")
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := NovoDiretorio("")
	if err := dir.Registrar(ana.Publica()); err != nil {
		t.Fatal(err)
	}
	relogio := time.Now()
	dir.agora = func() time.Time { return relogio }
	v := NovoVerificador(dir, time.Minute)
	v.agora = func() time.Time { return relogio }
	return ana, dir, v, &relogio
}

func TestPEMIdaEVolta(t *testing.T) {
	par, _ := GerarParDeChaves()
	pubPEM, _ := par.PublicaPEM()
	privPEM, _ := par.PrivadaPEM()

	pub, err := ParsePublicaPEM(pubPEM)
	if err != nil || !pub.Equal(par.Publica) {
		t.Fatalf("chave publica nao sobreviveu ao PEM: %v", err)
	}
	par2, err := ParsePrivadaPEM(privPEM)
	if err != nil || !par2.Privada.Equal(par.Privada) || !par2.Publica.Equal(par.Publica) {
		t.Fatalf("chave privada nao sobreviveu ao PEM: %v", err)
	}
	if _, err := ParsePublicaPEM(privPEM); !errors.Is(err, ErrPEMInvalido) {
		t.Errorf("PEM privado aceito como publico: %v", err)
	}
	if _, err := ParsePrivadaPEM([]byte("lixo")); !errors.Is(err, ErrPEMInvalido) {
		t.Errorf("lixo aceito como PEM: %v", err)
	}
}

func TestAssinarEVerificarTodosOsTipos(t *testing.T) {
	dir, _ := NovoDiretorio("")
	v := NovoVerificador(dir, time.Minute)
	for _, tipo := range []TipoEntidade{Passageiro, Motorista, Empresa} {
		ident, err := NovaIdentidade(tipo, "x1")
		if err != nil {
			t.Fatal(err)
		}
		_ = dir.Registrar(ident.Publica())
		env, _ := ident.Assinar(pedido{CaronaID: 7, Origem: "Feira"})
		var got pedido
		if err := v.VerificarEExtrair(env, &got); err != nil {
			t.Fatalf("%s: %v", tipo, err)
		}
		if got.CaronaID != 7 || got.Origem != "Feira" {
			t.Errorf("%s: payload alterado: %+v", tipo, got)
		}
	}
}

func TestAdulteracaoDetectada(t *testing.T) {
	ana, _, v, _ := cenario(t)

	casos := map[string]func(*EnvelopeAssinado){
		"payload":    func(e *EnvelopeAssinado) { e.Payload = json.RawMessage(`{"carona_id":8,"origem":"Feira"}`) },
		"signatario": func(e *EnvelopeAssinado) { e.Signatario = "bia" },
		"timestamp":  func(e *EnvelopeAssinado) { e.Timestamp++ },
		"nonce":      func(e *EnvelopeAssinado) { e.Nonce = strings.Repeat("0", 32) },
		"assinatura": func(e *EnvelopeAssinado) { e.Assinatura = "AAAA" },
	}
	for nome, alterar := range casos {
		env, _ := ana.Assinar(pedido{CaronaID: 7, Origem: "Feira"})
		alterar(env)
		if err := v.Verificar(env); err == nil {
			t.Errorf("adulteracao de %s nao foi detectada", nome)
		}
	}
}

func TestTipoNaoPodeSerTrocado(t *testing.T) {
	// "ana" passageira nao pode se passar por motorista "ana" registrado com outra chave.
	ana, dir, v, _ := cenario(t)
	motorista, _ := NovaIdentidade(Motorista, "ana")
	_ = dir.Registrar(motorista.Publica())

	env, _ := ana.Assinar(pedido{})
	env.Tipo = Motorista
	if err := v.Verificar(env); !errors.Is(err, ErrAssinaturaInvalida) {
		t.Errorf("esperava ErrAssinaturaInvalida, veio %v", err)
	}
}

func TestReformatarJSONNaoInvalida(t *testing.T) {
	ana, _, v, _ := cenario(t)
	env, _ := ana.Assinar(pedido{CaronaID: 1, Origem: "A"})
	env.Payload = json.RawMessage("{ \"carona_id\": 1,\n  \"origem\": \"A\" }")
	if err := v.Verificar(env); err != nil {
		t.Errorf("reformatacao de espacos nao deveria invalidar: %v", err)
	}
}

func TestSignatarioDesconhecidoERevogado(t *testing.T) {
	ana, dir, v, _ := cenario(t)
	intruso, _ := NovaIdentidade(Passageiro, "intruso")
	env, _ := intruso.Assinar(pedido{})
	if err := v.Verificar(env); !errors.Is(err, ErrSignatarioDesconhecido) {
		t.Errorf("esperava ErrSignatarioDesconhecido, veio %v", err)
	}

	if err := dir.Revogar(Passageiro, "ana"); err != nil {
		t.Fatal(err)
	}
	env, _ = ana.Assinar(pedido{})
	if err := v.Verificar(env); !errors.Is(err, ErrIdentidadeRevogada) {
		t.Errorf("esperava ErrIdentidadeRevogada, veio %v", err)
	}
}

func TestJanelaDeTempoEReplay(t *testing.T) {
	ana, _, v, relogio := cenario(t)

	env, _ := ana.Assinar(pedido{})
	if err := v.Verificar(env); err != nil {
		t.Fatal(err)
	}
	if err := v.Verificar(env); !errors.Is(err, ErrReplay) {
		t.Errorf("replay nao detectado: %v", err)
	}

	antigo, _ := ana.assinarEm(pedido{}, relogio.Add(-5*time.Minute))
	if err := v.Verificar(antigo); !errors.Is(err, ErrTimestampForaDaJanela) {
		t.Errorf("envelope antigo aceito: %v", err)
	}
	futuro, _ := ana.assinarEm(pedido{}, relogio.Add(5*time.Minute))
	if err := v.Verificar(futuro); !errors.Is(err, ErrTimestampForaDaJanela) {
		t.Errorf("envelope do futuro aceito: %v", err)
	}

	// Depois que a retencao expira o nonce e esquecido (memoria limitada);
	// nesse ponto o timestamp ja esta fora da janela, entao o replay segue barrado.
	*relogio = relogio.Add(10 * time.Minute)
	if err := v.Verificar(env); !errors.Is(err, ErrTimestampForaDaJanela) {
		t.Errorf("replay tardio aceito: %v", err)
	}
	if len(v.vistos) > 1 {
		t.Errorf("nonces antigos nao foram limpos: %d", len(v.vistos))
	}
}

func TestEnvelopeInvalidoNaoQueimaNonce(t *testing.T) {
	ana, _, v, _ := cenario(t)
	env, _ := ana.Assinar(pedido{})
	ruim := *env
	ruim.Assinatura = "AAAA"
	_ = v.Verificar(&ruim)
	if err := v.Verificar(env); err != nil {
		t.Errorf("envelope legitimo recusado apos tentativa forjada: %v", err)
	}
}

func TestVerificarPara(t *testing.T) {
	ana, dir, v, _ := cenario(t)
	bia, _ := NovaIdentidade(Passageiro, "bia")
	_ = dir.Registrar(bia.Publica())

	envBia, _ := bia.Assinar(pedido{})
	if err := v.VerificarPara(envBia, Passageiro, "ana"); !errors.Is(err, ErrSignatarioInesperado) {
		t.Errorf("bia agindo como ana: %v", err)
	}
	envAna, _ := ana.Assinar(pedido{})
	if err := v.VerificarPara(envAna, Passageiro, "ana"); err != nil {
		t.Error(err)
	}
}

func TestRegistroNaoPermiteTrocarChave(t *testing.T) {
	ana, dir, _, _ := cenario(t)
	if err := dir.Registrar(ana.Publica()); err != nil {
		t.Errorf("registro repetido da mesma chave deveria ser idempotente: %v", err)
	}
	outra, _ := NovaIdentidade(Passageiro, "ana")
	if err := dir.Registrar(outra.Publica()); !errors.Is(err, ErrChaveDivergente) {
		t.Errorf("troca de chave aceita: %v", err)
	}
}

func TestRegistrarIgnoraImpressaoInformada(t *testing.T) {
	dir, _ := NovoDiretorio("")
	x, _ := NovaIdentidade(Empresa, "B")
	info := x.Publica()
	info.Impressao = "falsa"
	_ = dir.Registrar(info)
	got, _ := dir.Buscar(Empresa, "B")
	if got.Impressao != x.Impressao() {
		t.Error("impressao deveria ser recalculada a partir da chave")
	}
}

func TestProvaDePosse(t *testing.T) {
	dir, _ := NovoDiretorio("")
	ana, _ := NovaIdentidade(Passageiro, "ana")
	prova, _ := ana.ProvaDePosse()
	if err := dir.RegistrarComProva(prova, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, ok := dir.Buscar(Passageiro, "ana"); !ok {
		t.Fatal("nao registrou")
	}

	// Impostor tenta registrar a chave de outra pessoa como se fosse sua: precisa
	// da chave privada, que nao tem. A prova assinada por ele mesmo nao cobre "carlos".
	impostor, _ := NovaIdentidade(Passageiro, "mallory")
	p, _ := impostor.Assinar(RegistroChave{Tipo: Passageiro, ID: "carlos", ChavePublica: impostor.Publica().ChavePublica})
	if err := dir.RegistrarComProva(p, time.Minute); !errors.Is(err, ErrSignatarioInesperado) {
		t.Errorf("prova com id alheio aceita: %v", err)
	}

	// Registrar a chave publica de uma vitima: sem a privada, a assinatura nao confere.
	vitima, _ := NovaIdentidade(Passageiro, "vitima")
	p, _ = impostor.Assinar(RegistroChave{Tipo: Passageiro, ID: "vitima", ChavePublica: vitima.Publica().ChavePublica})
	p.Signatario = "vitima"
	if err := dir.RegistrarComProva(p, time.Minute); !errors.Is(err, ErrAssinaturaInvalida) {
		t.Errorf("prova sem posse da chave aceita: %v", err)
	}

	velha, _ := ana.assinarEm(RegistroChave{}, time.Now().Add(-time.Hour))
	if err := dir.RegistrarComProva(velha, time.Minute); err == nil {
		t.Error("prova vencida aceita")
	}
}

func TestArmazemPersisteEReaproveita(t *testing.T) {
	base := t.TempDir()
	a := NovoArmazem(base)

	id1, criada, err := a.CarregarOuCriar(Empresa, "A")
	if err != nil || !criada {
		t.Fatalf("criar: %v criada=%v", err, criada)
	}
	id2, criada, err := NovoArmazem(base).CarregarOuCriar(Empresa, "A")
	if err != nil || criada {
		t.Fatalf("recarregar: %v criada=%v", err, criada)
	}
	if id1.Impressao() != id2.Impressao() {
		t.Error("chave mudou entre execucoes")
	}

	// assinatura feita antes do "reinicio" continua valida
	dir, _ := NovoDiretorio("")
	_ = dir.Registrar(id1.Publica())
	env, _ := id2.Assinar(pedido{CaronaID: 1})
	if err := NovoVerificador(dir, time.Minute).Verificar(env); err != nil {
		t.Error(err)
	}

	if runtime.GOOS != "windows" {
		caminhoPriv, _ := a.caminhos(Empresa, "A")
		st, _ := os.Stat(caminhoPriv)
		if st.Mode().Perm() != 0o600 {
			t.Errorf("chave privada com permissao %v, esperado 0600", st.Mode().Perm())
		}
	}
}

func TestArmazemNaoSobrescreveChaveCorrompida(t *testing.T) {
	a := NovoArmazem(t.TempDir())
	_, _, _ = a.CarregarOuCriar(Motorista, "joao")
	caminhoPriv, _ := a.caminhos(Motorista, "joao")
	_ = os.WriteFile(caminhoPriv, []byte("corrompido"), 0o600)
	if _, _, err := a.CarregarOuCriar(Motorista, "joao"); err == nil {
		t.Error("chave corrompida foi sobrescrita silenciosamente")
	}
}

func TestArmazemLoginsEstranhosNaoEscapamDoDiretorio(t *testing.T) {
	base := t.TempDir()
	a := NovoArmazem(base)
	for _, id := range []string{"../../etc/passwd", "joão da silva", `a\b/c`} {
		if _, _, err := a.CarregarOuCriar(Passageiro, id); err != nil {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, _, err := a.CarregarOuCriar(Passageiro, ""); !errors.Is(err, ErrIDInvalido) {
		t.Errorf("id vazio aceito: %v", err)
	}
	if _, _, err := a.CarregarOuCriar("admin", "x"); !errors.Is(err, ErrTipoInvalido) {
		t.Errorf("tipo invalido aceito: %v", err)
	}
	if _, err := os.Stat(base + "/../etc"); err == nil {
		t.Error("escapou do diretorio de dados")
	}
}

func TestDiretorioPersiste(t *testing.T) {
	base := t.TempDir()
	d1, _ := NovoDiretorio(base)
	b, _ := NovaIdentidade(Empresa, "B")
	if err := d1.Registrar(b.Publica()); err != nil {
		t.Fatal(err)
	}
	_ = d1.Revogar(Empresa, "B")

	d2, err := NovoDiretorio(base)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := d2.Buscar(Empresa, "B")
	if !ok || got.Impressao != b.Impressao() || !got.Revogada {
		t.Errorf("diretorio nao persistiu corretamente: %+v ok=%v", got, ok)
	}
	// registrar de novo a mesma chave nao pode "desrevogar"
	_ = d2.Registrar(b.Publica())
	if got, _ := d2.Buscar(Empresa, "B"); !got.Revogada {
		t.Error("re-registro desfez a revogacao")
	}
}

func TestConcorrencia(t *testing.T) {
	ana, _, v, _ := cenario(t)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			env, _ := ana.Assinar(pedido{CaronaID: i})
			if err := v.Verificar(env); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
}

func TestHandlerIdentidade(t *testing.T) {
	a, _ := NovaIdentidade(Empresa, "A")
	srv := httptest.NewServer(HandlerIdentidade(a))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var pub IdentidadePublica
	_ = json.NewDecoder(resp.Body).Decode(&pub)
	if pub.Impressao != a.Impressao() || strings.Contains(pub.ChavePublica, "PRIVATE") {
		t.Errorf("resposta inesperada: %+v", pub)
	}
	resp2, _ := http.Post(srv.URL, "application/json", nil)
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST deveria ser 405, veio %d", resp2.StatusCode)
	}
}
