<p align="center"><img src="logo.png" alt="Batedor" width="420"></p>


O Batedor procura **falhas de segurança ainda não conhecidas** no código-fonte de linguagens e
frameworks open source, e só aceita uma falha que um PoC tenha **provado por execução** num
laboratório selado. Ele não audita aplicações: o alvo é o próprio interpretador ou framework
(php-src, Laravel, Node.js, Express, React…).

Quem levanta e testa hipóteses é um LLM (sempre pelo [arauto](#llm-pelo-arauto)). Quem decide é
o programa: os vereditos saem de tabelas em código, a partir da saída real do PoC, nunca da
opinião do modelo. O resultado é um laudo para um humano revisar e reportar ao fornecedor, e um
export no formato do Sentinela.

> **COMPROVADO não é CVE.** `CVE_CANDIDATA` é o teto da máquina; quem atribui CVE é o
> fornecedor, depois que uma pessoa revisa e reporta o achado.

## Como funciona

```
 tag do alvo ──► mapa de leitura ──► ciclo de caça ──────────────────────────► etapa 8 ──► etapa 9 ──► laudo
                 (o que ler primeiro)  hipótese → revisor → comprovador ‖ refutador   (3 portões)  (reprodução)  + export
                                                    │
                                                    └──► PoC no lab selado → veredito por tabela
```

1. **Mapa de leitura.** O acoplador indexa a tag (símbolos, chamadas, sinais de entrada e sinks) e
   o Batedor ordena os arquivos e as partes do código pelo que mais vale ler. O histórico de falhas
   do alvo (advisories do GitHub, índice do Node.js) ajuda a ordenar e a não repetir o que já se
   conhece.
2. **Ciclo de caça**, parte por parte:
   - **hipótese**: o modelo lê uma parte inteira e propõe no máximo 4 falhas concretas, ou nenhuma;
   - **revisor**: corta o que não é concreto, não é do alvo ou já é conhecido;
   - **comprovador**: escreve um PoC com nonce, controle positivo e controle negativo;
   - **refutador**: em paralelo, tenta derrubar a hipótese apontando a guarda no código.
3. **Lab selado.** O PoC roda num container sem rede, com raiz só leitura e sem capacidades. O
   veredito sai dos marcadores que o PoC imprimiu: `COMPROVADO`, `REFUTADO`,
   `REFUTADO_POR_EXECUCAO` ou `INVALIDO` (quando o próprio experimento falhou).
4. **Etapa 8**, sobre cada `COMPROVADO`, em três portões:
   - **integridade**: o PoC mediu o código do alvo, e não um dublê;
   - **ineditismo**: a falha não está em advisory, changelog ou commit conhecido;
   - **modelo de ameaça**: o fornecedor chamaria isto de falha *dele*, pela régua *dele*.

   Rótulos: `CVE_CANDIDATA`, `NAO_E_CVE`, `CONHECIDA` ou `NAO_MEDIDO`.
5. **Etapa 9.** Um roteiro de reprodução para o engenheiro do fornecedor, conferido por execução
   no lab.

## Acopladores

Cada linguagem ou framework entra no Batedor como uma **imagem Docker local** que segue o
[contrato v1](acopladores/CONTRATO.md). Para integrar, basta informar a imagem: o Batedor roda o
autoteste do acoplador (amostra, controles do lab, prompts) e só deixa usar o que passou e foi
aprovado.

| acoplador | alvo | como prova | sai de |
|---|---|---|---|
| `php` | php-src, o interpretador em C | a tag compilada com AddressSanitizer e UBSan; o efeito é o relatório do sanitizer | `batedor-base-php:1` |
| `laravel` | laravel/framework | o framework instalado pelo composer na versão da tag | `batedor-base-php:1` |
| `node` | nodejs/node (o `lib/` em JavaScript) | o binário oficial da tag, conferido pelo SHA-256 | `node:24-bookworm-slim` |
| `express` | expressjs/express | o código da tag com as dependências do npm | `batedor-acoplador-node:1` |
| `react` | react, react-dom e React Server Components | os pacotes publicados na versão da tag | `batedor-acoplador-node:1` |

`acopladores/php-base` é só a imagem base PHP (não se integra). Para escrever um acoplador novo,
copie [`acopladores/template`](acopladores/template/) e siga o [contrato](acopladores/CONTRATO.md).

## Requisitos

- Docker (com Compose) e `make`. Todo o resto roda em container, inclusive os testes e a
  compilação.
- O **arauto** (antigo alfred), o serviço de LLM que roda no host. O Batedor nunca chama API de modelo
  diretamente.
- Uma pasta de dados no host (padrão `/mnt/dados/batedor`).

## Subir

```bash
sudo install -d -o 1000 -g 1000 -m 750 /mnt/dados/batedor   # uma vez
make configurar        # cria .env a partir de .env.exemplo (revise os valores)
make subir             # constrói a imagem e sobe web, worker e proxy-docker
make diagnostico       # prova de ponta a ponta; deve terminar em "tudo passou"
make acopladores       # constrói as imagens dos acopladores
make token             # token para entrar no site
```

Site: <http://127.0.0.1:8790> (só no loopback; o token vale para tudo).

## Usar

Tudo o que o site faz também está na CLI do worker:

```bash
B="docker compose exec worker batedor"

$B acoplador adicionar batedor-acoplador-laravel:1   # inspeciona a imagem e roda o autoteste
$B acoplador aprovar <id>                            # só com o autoteste verde
$B lab controle --acoplador laravel --tag v13.37.0   # prova o lab: controles positivo, negativo, harness e rede
$B mapa --acoplador laravel --tag v13.37.0           # mapa de leitura da tag
$B rodada ensaio  --acoplador laravel                # confere tudo SEM chamar modelo
$B rodada iniciar --acoplador laravel --horas 2 --memoria --memoria-use
$B rodada laudo <id>                                 # o laudo em Markdown
$B sondar                                            # uma chamada real e curta em cada casa do arauto
```

Para um alvo compilado (php-src), há ainda:

```bash
$B lab estabilidade --acoplador php --tag php-8.6.1 --vezes 300   # o runtime não pode cair à toa
$B lab poc --acoplador php --tag php-8.6.0 --arquivo poc.php      # roda um PoC qualquer no lab
```

No site: painel, acopladores, nova rodada, rodada ao vivo, achados, laudos, mapas, chamadas ao
modelo, log, jobs e a tela **Modelos**.

## LLM pelo arauto

O modelo padrão, em todos os papéis, é `openrouter:deepseek/deepseek-v4.1-flash-1017`. A tela
**Modelos** edita a política de duas formas: **simplificada** (campos e seletores, com um atalho
para usar um modelo só em tudo) ou **completa** (o JSON). Cada versão fica no histórico.

Com um modelo só, quem valida uma hipótese é o mesmo modelo que a levantou. O laudo, o portão do
modelo de ameaça e o export do Sentinela sinalizam isso em cada achado. A política mista (casas
Claude e GPT) separa quem propõe de quem julga.

## Segurança

| serviço | faz | acesso ao Docker |
|---|---|---|
| `web` | site e API | **nenhum** (nem rede com o proxy) |
| `worker` | executa os jobs da fila | só pelo `proxy-docker` |
| `proxy-docker` | único com o socket; filtra a API | socket |

O proxy recusa por padrão. Passa só:
- leitura inofensiva;
- criação de container **com** as travas: sem privilégio, sem rede ou PID do host, `cap-drop ALL`,
  `no-new-privileges`, raiz só leitura, limite de memória e processos, montagens só da pasta de
  dados;
- operações em recurso com o rótulo `batedor.gerenciado=1`;
- download só de imagem da lista `BATEDOR_PROXY_IMAGENS_PULL` (vazia por padrão).

Os acopladores são imagens locais, usadas pelo digest aprovado. O PoC roda sem rede; só o preparo
do lab baixa dependências. O checklist do site, item a item, com o teste de cada regra, está em
[docs/SEGURANCA.md](docs/SEGURANCA.md).

## O que não está neste repositório

Os **resultados de rodadas reais** ficam fora (`.gitignore`): achados, PoCs e saídas do lab podem
ser falhas ainda não reportadas aos fornecedores. Os testes que dependem desses dados são pulados
quando eles não existem. Os PoCs em `testdata/retro/` são de falhas já publicadas.

## Desenvolvimento

```bash
make verificar         # gofmt + go vet + go test -race, tudo em container
```

| pasta | conteúdo |
|---|---|
| `cmd/batedor` | binário único (web, worker, proxy-docker, CLI) |
| `internal/config` | configuração só por ambiente; nada fixo no código |
| `internal/store` | SQLite (WAL) + migrações embutidas |
| `internal/fila` | fila de jobs web → worker |
| `internal/docker`, `internal/proxydocker` | cliente mínimo da Engine API e as regras do proxy |
| `internal/worker` | executor dos jobs (acoplador, lab, mapa, rodada, comprovação) |
| `internal/acoplador` | manifesto, validação, prompts e registro dos acopladores |
| `internal/mapa`, `internal/corpus`, `internal/fonte` | mapa de leitura, falhas conhecidas, espelho git |
| `internal/caca`, `internal/comprovacao`, `internal/nucleo` | ciclo de caça, etapas 8 e 9, vereditos |
| `internal/lab`, `internal/sandbox` | lab selado e execução dos comandos dos acopladores |
| `internal/llm`, `internal/sentinela` | arauto (roteador, política de modelos) e export do Sentinela |
| `internal/web` | site (travas de segurança, telas, identidade visual) |
| `internal/estados` | resultado tri-valorado: `indisponivel` nunca é `reprovou` |
| `acopladores/` | o contrato, o template e os acopladores |

O logo original fica em `logo.png`; as versões servidas pelo site estão em
`internal/web/estatico/`.
