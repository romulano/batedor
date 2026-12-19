# Tudo roda em container: o host só precisa de Docker e make.

GO_IMAGEM  := golang:1.27-bookworm
CACHE      := $(HOME)/.cache/batedor-go
UID_GID    := $(shell id -u):$(shell id -g)
GO         := docker run --rm -u $(UID_GID) -v $(CURDIR):/src -v $(CACHE):/cache \
              -e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod -e HOME=/tmp -w /src $(GO_IMAGEM)

.PHONY: ajuda configurar dependencias teste vet formato verificar imagem subir parar logs estado diagnostico token acopladores base-php acoplador-php acoplador-laravel acoplador-node acoplador-express acoplador-react paridade

ajuda:
	@echo "make configurar   cria .env a partir de .env.exemplo (se não existir)"
	@echo "make teste        roda os testes (go test) em container"
	@echo "make verificar    formato + vet + testes"
	@echo "make imagem       constrói a imagem batedor"
	@echo "make subir        sobe web, worker e proxy-docker"
	@echo "make diagnostico  prova de ponta a ponta (worker -> proxy -> sandbox)"
	@echo "make token        mostra o token de acesso ao site"
	@echo "make acopladores  constrói as imagens locais dos acopladores (php, laravel, node, express, react)"
	@echo "make paridade CLONE=<clone laravel> SAIDA=<pasta>  prepara e roda a paridade com o projeto antigo"
	@echo "make parar        derruba tudo"

configurar:
	@test -f .env || (cp .env.exemplo .env && echo ".env criado — revise BATEDOR_DADOS_HOST")

$(CACHE):
	@mkdir -p $(CACHE)

dependencias: $(CACHE)
	$(GO) go mod tidy

teste: $(CACHE)
	$(GO) go test -race -count=1 ./...

vet: $(CACHE)
	$(GO) go vet ./...

formato: $(CACHE)
	@out=$$($(GO) gofmt -l cmd internal); if [ -n "$$out" ]; then echo "fora do gofmt:"; echo "$$out"; exit 1; fi

verificar: formato vet teste

imagem:
	docker compose build

subir:
	docker compose up -d --build

parar:
	docker compose down

logs:
	docker compose logs -f --tail=100

estado:
	docker compose exec web batedor estado

diagnostico:
	docker compose exec web batedor diagnostico

token:
	docker compose exec web batedor token

# Acopladores: imagens LOCAIS (D10). Integração: batedor acoplador adicionar <imagem>.
# base-php não é acoplador: é a imagem de onde saem o php (php-src) e o laravel.
acopladores: acoplador-php acoplador-laravel acoplador-node acoplador-express acoplador-react

base-php:
	docker build -t batedor-base-php:1 acopladores/php-base

acoplador-php: base-php
	docker build -t batedor-acoplador-php:1 acopladores/php-src

acoplador-laravel: base-php
	docker build -t batedor-acoplador-laravel:1 acopladores/laravel

# node é linguagem e base: express e react saem da imagem dele.
acoplador-node:
	docker build -t batedor-acoplador-node:1 acopladores/node

acoplador-express: acoplador-node
	docker build -t batedor-acoplador-express:1 acopladores/express

acoplador-react: acoplador-node
	docker build -t batedor-acoplador-react:1 acopladores/react

# Paridade com o projeto antigo (só leitura dos dados extraídos em testdata/mapa).
paridade: $(CACHE)
	@test -n "$(CLONE)" -a -n "$(SAIDA)" || (echo "uso: make paridade CLONE=<clone> SAIDA=<pasta>"; exit 2)
	testdata/mapa/preparar-paridade.sh $(CLONE) $(SAIDA)
	docker run --rm -u $(UID_GID) -v $(CURDIR):/src -v $(CACHE):/cache -v $(SAIDA):$(SAIDA):ro -v $(CLONE):$(CLONE):ro \
	  -e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod -e HOME=/tmp -e BATEDOR_PARIDADE=$(SAIDA) -e BATEDOR_PARIDADE_CLONE=$(CLONE) \
	  -w /src $(GO_IMAGEM) go test -count=1 -run Paridade -v ./internal/mapa/ ./internal/corpus/
