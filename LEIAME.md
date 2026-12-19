<p align="center"><img src="logo.png" alt="Batedor" width="420"></p>

# Batedor

Caça de CVE inédita em **linguagens e frameworks** open source, com prova por execução em lab
selado. Componente do Sentinela. Plano completo: [PLANO.md](PLANO.md).

**Estado: F0–F9 concluídas** (andamento em [PLANO.md §13](PLANO.md)). Modelo padrão, em todos os
papéis, via alfred: `openrouter:deepseek/deepseek-v4.1-flash-1017` (trocável na tela **Modelos**).

## Subir

Só precisa de Docker e `make` no host.

```bash
sudo install -d -o 1000 -g 1000 -m 750 /mnt/dados/batedor   # uma vez
make configurar        # cria .env a partir de .env.exemplo
make subir             # constrói a imagem e sobe web, worker e proxy-docker
make diagnostico       # prova de ponta a ponta; deve terminar em "tudo passou"
make token             # token para entrar no site
```

Site: <http://127.0.0.1:8790>

## Acopladores

Cada linguagem ou framework é uma imagem LOCAL que segue o [contrato v1](acopladores/CONTRATO.md).
Construa com `make acopladores` e integre informando só a imagem:

```bash
docker compose exec worker batedor acoplador adicionar batedor-acoplador-php:1   # roda o autoteste
docker compose exec worker batedor acoplador aprovar <id>
docker compose exec worker batedor lab controle --acoplador php --tag php-8.6.1
```

| acoplador | alvo | pasta | sai de |
|---|---|---|---|
| `php` | php-src (o interpretador, em C) | `acopladores/php-src` | `batedor-base-php:1` |
| `laravel` | laravel/framework | `acopladores/laravel` | `batedor-base-php:1` |
| `node` | nodejs/node (o `lib/` em JavaScript) | `acopladores/node` | `node:24-bookworm-slim` |
| `express` | expressjs/express | `acopladores/express` | `batedor-acoplador-node:1` |
| `react` | facebook/react (react, react-dom, RSC) | `acopladores/react` | `batedor-acoplador-node:1` |

`acopladores/php-base` é só a imagem base PHP (não se integra). Para um novo: `acopladores/template`.

## O que roda onde

| serviço | faz | acesso ao Docker |
|---|---|---|
| `web` | site e API | **nenhum** (nem rede com o proxy) |
| `worker` | executa os jobs da fila | só pelo `proxy-docker` |
| `proxy-docker` | único com o socket; filtra a API | socket |

Fora do Docker: o próprio Docker, o alfred (serviço do host) e a pasta de dados.

O proxy recusa por padrão. Passa só: leitura inofensiva; criação de container **com** as travas
(sem privilégio, sem rede/PID do host, `cap-drop ALL`, `no-new-privileges`, raiz só leitura, limite
de memória e processos, montagens só da pasta de dados); operações em recurso com o rótulo
`batedor.gerenciado=1`; download só de imagem da lista `BATEDOR_PROXY_IMAGENS_PULL` (vazia por padrão).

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
| `internal/docker` | cliente mínimo da Engine API; `Rodar` aplica as travas do sandbox |
| `internal/proxydocker` | regras do proxy |
| `internal/worker` | executor dos jobs (acoplador, lab, mapa, rodada, comprovação) |
| `internal/acoplador` | manifesto, validação, prompts e registro dos acopladores |
| `internal/mapa`, `internal/corpus`, `internal/fonte` | mapa de leitura, falhas conhecidas (etapa 0), espelho git |
| `internal/caca`, `internal/comprovacao`, `internal/nucleo` | ciclo de caça, etapas 8–9, vereditos |
| `internal/lab`, `internal/sandbox` | lab selado e execução dos comandos dos acopladores |
| `internal/llm`, `internal/sentinela` | alfred (roteador, política de modelos) e export do Sentinela |
| `internal/web` | site (travas de segurança, telas, identidade visual) |
| `internal/estados` | resultado tri-valorado: `indisponivel` nunca é `reprovou` |

O logo original fica em `logo.png`; as versões servidas pelo site (`logo.webp`, `marca.webp`,
`favicon.png`) estão em `internal/web/estatico/`.
