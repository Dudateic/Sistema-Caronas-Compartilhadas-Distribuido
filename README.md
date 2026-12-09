# VaiJunto — Consórcio de Caronas Compartilhadas com Blockchain

> TEC502 — Concorrência e Conectividade · Problema 3 · UEFS[cite: 1]

Sistema distribuído de caronas compartilhadas com trechos multi-empresa, confirmação atômica via **Two-Phase Commit (2PC)** e livro-razão distribuído (**blockchain permissionada**) para registro descentralizado, auditável e à prova de adulteração de créditos, pagamentos, cancelamentos e reputação[cite: 1, 2]. Cada empresa mantém seu próprio servidor, seus usuários, seu armazenamento isolado e sua autonomia operacional, sem servidor central ou base compartilhada[cite: 1, 2].

## Sumário

1. [Arquitetura e Segurança](#arquitetura-e-segurança)
2. [Como Funciona](#como-funciona)
3. [Requisitos](#requisitos)
4. [Execução](#execução)
5. [Clientes e Auditoria Independente](#clientes-e-auditoria-independente)
6. [API REST Entre Servidores](#api-rest-entre-servidores)
7. [Testes e Simulador](#testes-e-simulador)
8. [Demonstração de Falha e Adulteração](#demonstração-de-falha-e-adulteração)
9. [Configuração](#configuração)
10. [Estrutura do Repositório](#estrutura-do-repositório)

## Arquitetura e Segurança

```mermaid
flowchart LR
    subgraph A["Empresa A · 172.16.201.9"]
        direction TB
        CA["Clientes<br/>motorista / passageiro<br/>(Chaves Ed25519 locais)"] -->|TCP :6060| SA["Servidor A<br/>+ Consenso PoA"]
        SA --- DA[("dados/empresa_A<br/>caronas · usuários · reservas<br/>logs 2PC · blockchain.json")]
    end
    subgraph B["Empresa B · 172.16.201.11"]
        direction TB
        CB["Clientes<br/>motorista / passageiro<br/>(Chaves Ed25519 locais)"] -->|TCP :7070| SB["Servidor B<br/>+ Consenso PoA"]
        SB --- DB[("dados/empresa_B<br/>caronas · usuários · reservas<br/>logs 2PC · blockchain.json")]
    end
    subgraph C["Empresa C · 172.16.201.12"]
        direction TB
        CC["Clientes<br/>motorista / passageiro<br/>(Chaves Ed25519 locais)"] -->|TCP :8080| SC["Servidor C<br/>+ Consenso PoA"]
        SC --- DC[("dados/empresa_C<br/>caronas · usuários · reservas<br/>logs 2PC · blockchain.json")]
    end
    SA <-->|"REST (HTTP/JSON + Ed25519)"| SB
    SB <-->|"REST (HTTP/JSON + Ed25519)"| SC
    SA <-->|"REST (HTTP/JSON + Ed25519)"| SC

```

* Cada empresa armazena **exclusivamente** seus próprios dados em `dados/empresa_X/` (arquivos JSON, logs `WAL` do 2PC e `blockchain.json`), sem banco compartilhado nem operador financeiro central.


* Clientes (`motorista` e `passageiro`) mantêm suas chaves privadas Ed25519 localmente (`~/.vaijunto/chaves/`), assinam suas operações antes do envio e comunicam-se com o servidor da sua própria empresa via TCP.


* A comunicação inter-servidores ocorre via API REST (HTTP/JSON) com envelopes assinados em Ed25519, janela de tempo e proteção *anti-replay*.

### Conceitos que Sustentam a Segurança do Sistema

* **Identidade e Atribuição Criptográfica (Ed25519):** cada empresa e usuário possui identidade Ed25519 com verificação de assinatura e prova de posse, impedindo que um participante gaste créditos alheios, reserve em nome de outro ou lance avaliações sem autoria verificável.


* **Imutabilidade (SHA-256 + Raiz de Merkle):** blocos encadeiam hashes SHA-256 e calculam `RaizTransacoes` (árvore de Merkle), persistidos atomicamente em `blockchain.json`. Qualquer alteração em transações ou blocos anteriores invalida os hashes/raízes subsequentes.


* **Moeda Digital, Escrow e Divisão Atômica:** saldos em centavos com `Nonce` sequencial por conta bloqueiam gasto duplo e *replay*. Na confirmação da reserva via 2PC, o valor é retido em *escrow* (`TxBloqueioPagamento`) e liquidado (`TxLiquidacaoViagem`) na conclusão apenas se a soma das divisões entre motoristas (de uma ou várias empresas) for exata — sem pagamento parcial.


* **Cancelamento Determinístico na Rede:** `TxCancelamento` compara `tx.Timestamp` com `PrazoCancelamento` na máquina de estados de todos os nós. Dentro do prazo, devolve 100% ao passageiro; fora do prazo, retém o percentual acordado (dividido proporcionalmente entre os motoristas ou destinatário com conservação de centavos), devolve o restante e registra `cancelamento_tardio` na reputação.


* **Reputação Portável:** avaliações (1 a 5), ausências no embarque, cancelamentos tardios e denúncias (`TxReputacao`) são vinculadas à identidade do usuário com `EmpresaOrigem` e deduplicação por reserva, acompanhando o usuário caso mude de empresa sem que nenhuma empresa possa apagar ou editar seu histórico.


* **Consenso Permissionado (PoA com Quórum) e Tolerância a Falhas:** apenas validadores autorizados na `RedePermissionada` propõem e votam em blocos. Cada validador emite no máximo um voto por índice de bloco (evitando *forks*), e o bloco exige quórum de maioria simples ($\lfloor N/2 \rfloor + 1$). Com $N$ nós, a rede suporta até $\lfloor (N-1)/2 \rfloor$ falhas simultâneas.


* **Recuperação Automática e Rejeição de Adulteração:** nós que retornam de queda executam *catch-up* automático (`SincronizarComPares` / `IniciarSincronizacaoAutomatica`) adotando a maior cadeia válida. Se um nó tentar propagar histórico adulterado, a cadeia é rejeitada, o nó entra em quarentena e sua chave é revogada no diretório local sem intervenção manual.


* **Auditoria Independente (Offline):** qualquer participante pode auditar um itinerário, saldo ou usuário lendo `blockchain.json` diretamente do disco, sem consultar servidores.



## Como Funciona

**Pesquisa de Rotas:** O servidor consulta seu catálogo local e, em paralelo, invoca `GET /api/v1/trechos` nos servidores parceiros, montando itinerários via busca em profundidade (DFS). Se algum parceiro estiver indisponível ou sofrer *timeout*, a falha é registrada e a busca prossegue com os demais.

**Reserva Atômica (2PC + Ledger):** O servidor que recebe a reserva atua como coordenador:

1. Registra `INICIO` no log `WAL` com os participantes.
2. **Fase 1 (`PREPARE`):** solicita em paralelo o bloqueio local do assento em cada empresa detentora de trecho, registrando voto com `fsync`.
3. Se **todos** votarem SIM, o coordenador registra `COMMIT` (e compromete os créditos do passageiro em *escrow* no ledger de forma consistente com a confirmação); caso contrário, registra `ABORT` e libera os bloqueios.
4. **Fase 2 (`COMMIT` / `ABORT`):** propaga a decisão final em paralelo e mantém reenvios assíncronos em caso de falha temporária.

| Problema | Mecanismo |
| --- | --- |
| Atomicidade | Two-Phase Commit (2PC) sobre REST com `WAL` persistido por empresa + *escrow* atômico no ledger.

|
| Exclusão Mútua | *Mutex* local por assento/recurso; disputas concorrentes pela última vaga são serializadas. |
| Precedência | Ordem do *lock* no proprietário do recurso e relógios lógicos de Lamport; ordem total de blocos via consenso PoA com quórum ($\lfloor N/2 \rfloor + 1$).

|
| Deadlock | Ausência de esperas circulares; `PREPARE` rejeita imediatamente (`409`) quando não há vaga disponível. |
| Tolerância a Falhas | *Timeouts* no 2PC e consenso PoA tolerando até $\lfloor (N-1)/2 \rfloor$ nós inoperantes sem parar a rede.

|
| Coordenador Inoperacional | Terminação cooperativa entre participantes e reconciliação no reinício. |
| Recuperação e Adulteração | *Catch-up* automático de nós recuperados; detecção de adulteração com rejeição da cadeia, quarentena e revogação de chave.

|

## Requisitos

* Go 1.22+
* Docker e Docker Compose / Podman Compose (para emulação isolada em contêineres/máquinas distintas)


* `make`

## Execução

> **Atenção com portas:** use portas distintas para o listener TCP (clientes) e para a API REST HTTP (consórcio/consultas) para evitar conflito de *bind* (`address already in use`).

### 1. Três servidores na mesma máquina (Docker, IPs fixos)

| Empresa | IP | TCP (clientes) | REST publicada no host |
| --- | --- | --- | --- |
| A | `172.16.201.9` | 6060 | 9091 |
| B | `172.16.201.11` | 7070 | 9092 |
| C | `172.16.201.12` | 8080 | 9093 |

```bash
make up-local        # sobe A, B e C
make logs            # acompanha os logs
make down-local      # derruba tudo

```

Teste conectividade inter-servidores e endpoints da blockchain:

```bash
docker exec vaijunto-empresa-a wget -qO- [http://172.16.201.11:9090/api/v1/trechos](http://172.16.201.11:9090/api/v1/trechos)
curl -s http://localhost:9091/api/v1/blockchain/validar

```

### 2. Um contêiner/servidor por computador (Laboratório)



Em cada computador do laboratório, execute o nó da respectiva empresa em contêiner isolado apontando para os demais nós:

```bash
export URL_A=http://IP_DO_A:9091
export URL_B=http://IP_DO_B:9092
export URL_C=http://IP_DO_C:9093

make servidor-a      # no computador da empresa A
make servidor-b      # no computador da empresa B
make servidor-c      # no computador da empresa C

```

Libere as portas REST (**9091–9093**) e TCP de cada empresa no *firewall* local e valide o acesso entre máquinas:

```bash
curl http://IP_DO_B:9092/api/v1/trechos

```

### 3. Execução Local (Sem Docker)

```bash
go run ./aplicacao/servidor -tcp :6060 -http :18081
go run ./aplicacao/motorista -servidor localhost:6060
go run ./aplicacao/passageiro -servidor localhost:6060

```

### Limpar Dados

```bash
make clean-data

```

## Clientes e Auditoria Independente

### Clientes (Motorista e Passageiro)

```bash
make cliente-motorista-a    make cliente-passageiro-a
make cliente-motorista-b    make cliente-passageiro-b
make cliente-motorista-c    make cliente-passageiro-c

```

Ao cadastrar ou fazer login, o cliente carrega ou cria sua chave privada Ed25519 localmente (`~/.vaijunto/chaves/`) e assina as operações enviadas ao servidor da sua empresa.

### Auditoria Independente (Offline)

Permite auditar o ledger diretamente a partir de `blockchain.json`, sem depender de nenhum servidor:

```bash
# Validação criptográfica e resumo do ledger
go run ./aplicacao/auditor -ledger dados/blockchain.json

# Validação incluindo diretório de chaves públicas
go run ./aplicacao/auditor -ledger dados/blockchain.json -identidades dados

# Auditar itinerário/reserva, saldo (com extrato) ou usuário (saldo + reputação portável)
go run ./aplicacao/auditor -ledger dados/blockchain.json -reserva res_01
go run ./aplicacao/auditor -ledger dados/blockchain.json -saldo ana
go run ./aplicacao/auditor -ledger dados/blockchain.json -usuario ana -json

```

## API REST Entre Servidores

Prefixo base: `/api/v1` (JSON).

| Método | Rota | Função | Códigos |
| --- | --- | --- | --- |
| GET | `/trechos?origem=&destino=` | Consulta de trechos com assentos livres | 200 |
| POST | `/transacoes/prepare` | Fase 1 do 2PC (bloqueio local) | 200 (SIM) · 409 (NÃO) · 400 · 500 |
| POST | `/transacoes/commit` | Fase 2: confirmação definitiva | 200 · 404 · 409 · 500 |
| POST | `/transacoes/abort` | Fase 2: cancelamento e liberação | 200 · 409 · 500 |
| GET | `/transacoes/decisao?tx_id=` | Consulta da decisão final ao coordenador | 200 · 400 |
| GET | `/transacoes/estado?tx_id=` | Consulta de estado entre participantes | 200 · 400 |
| POST | `/trechos/cancelar` | Libera trecho previamente confirmado | 200 · 404 |
| POST | `/sync/status` | Reconciliação (anti-entropia) no reinício | 200 |
| POST | `/caronas/cancelada` | Notificação de cancelamento de carona | 200 |
| GET | `/blockchain` | Exporta blocos da cadeia local | 200 · 503 |
| GET | `/blockchain/validar` | Valida integridade da cadeia e assinaturas | 200 · 503 |
| GET | `/blockchain/saldo?conta=` | Consulta saldo e nonce no ledger | 200 · 503 |
| GET | `/blockchain/reputacao?usuario=` | Consulta reputação portável e histórico | 200 · 503 |
| POST | `/blockchain/proposta` | Recebe bloco proposto e retorna voto assinado | 200 · 400 · 401 · 409 |
| POST | `/blockchain/commit` | Recebe bloco confirmado com quórum de votos | 200 · 400 · 401 · 409 |

## Testes e Simulador

### Testes Automatizados

```bash
# Rodar toda a suíte com detector de corrida de dados
go test -v -race ./...

# Compilar todos os pacotes e binários
go build ./...

```

A suíte cobre:

* Identidade Ed25519, envelopes assinados, janela de tempo, *anti-replay* e revogação.
* Cadeia, raízes Merkle, emissão, transferências, bloqueio gasto duplo, *escrow*, divisão multi-empresa, cancelamento dentro/fora do prazo e reputação portável.
* Consenso PoA sobre HTTP, quórum com queda de nó, recuperação automática (*catch-up*), rejeição/quarentena/revogação de nó com histórico adulterado, integração cliente-2PC-ledger e auditoria *offline*.
* 2PC, exclusão mútua sob concorrência, ausência de *deadlock*, recuperação de falhas e invariantes do consórcio.

### Teste Ponta a Ponta e Simulador CLI

```bash
go build -o bin/servidor ./aplicacao/servidor
python3 tests/e2e/cancelamento.py ./bin/servidor

```

```bash
make up-local
make simulador COMPOSE="docker compose -f docker/docker-compose.yaml -f docker/docker-compose.local-ips.yaml"

```

## Demonstração de Falha e Adulteração

1. **Queda de nó e continuidade com quórum:** interrompa um nó (`docker stop vaijunto-empresa-c` ou pare o processo do nó). Com quórum atingido entre os nós restantes, a rede continua operando e, ao religar o nó, a sincronização automática recupera os blocos perdidos.


2. **Adulteração de histórico:** altere um bloco/valor no histórico de um nó e tente propagá-lo; os nós íntegros rejeitam a cadeia, colocam o nó adulterado em quarentena e revogam sua chave sem intervenção manual.


3. **Auditoria offline:** execute `go run ./aplicacao/auditor -ledger dados/blockchain.json` sobre o arquivo em disco para comprovar a integridade sem consultar servidores.



## Configuração

| Variável | Flag | Padrão | Descrição |
| --- | --- | --- | --- |
| `EMPRESA` | `-empresa` | `VAIJUNTO` | Nome da empresa no consórcio |
| `TCP_ADDR` | `-tcp` | `:8081` | Endereço TCP dos clientes |
| `HTTP_ADDR` | `-http` | `:8080` | Endereço da API REST entre servidores |
| `PARES` | `-pares` | vazio | `B=http://host:porta,C=http://host:porta` |
| `DADOS_DIR` | `-dados` | `dados` | Diretório de armazenamento persistente |
| `TTL_BLOQUEIO` | `-ttl-bloqueio` | `30s` | Tempo até participante consultar o coordenador |
| `TIMEOUT_PAR` | `-timeout-par` | `3s` | Timeout máximo para chamadas HTTP inter-servidores |

## Estrutura do Repositório

```text
aplicacao/
  servidor/        servidor de empresa (TCP clientes + REST parceiros + blockchain)
  motorista/       cliente do motorista (chave Ed25519 local + assinatura)
  passageiro/      cliente do passageiro (chave Ed25519 local + assinatura)
  auditor/         CLI de auditoria independente offline do ledger
  simulador/       simulador de carga e auditor de invariantes
componentes/
  identidade/      chaves Ed25519, envelopes assinados, diretório e verificador
  blockchain/      blocos, Merkle, estado, cancelamento, reputação, consenso PoA, HTTP e auditoria
  distribuido/     coordenador e participante do 2PC, WAL, relógio de Lamport
  rest/            handlers e cliente da API REST entre servidores
  servicos/        caronas, reservas, usuários, 2PC+ledger, busca de itinerários
  modelos/         estruturas de dados compartilhadas
  cliente_servidor/ protocolo TCP e helpers de identidade/assinatura
docker/            Dockerfile e docker-compose (normal e com IPs fixos)
docs/              especificação, 2PC e diagramas
tests/             testes automatizados (2PC, consenso, recuperação, adulteração, auditoria)

```