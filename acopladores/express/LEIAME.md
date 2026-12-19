# Acoplador express (framework back-end JavaScript)

Imagem: `batedor-acoplador-express:1` (contrato v1), `FROM batedor-acoplador-node:1` (depende: `node`).

- **Alvo**: `lib/` do repositório `expressjs/express` (application, request, response, utils, view,
  express). Roteamento (`router`), `qs`, `body-parser`, `send`, `serve-static` e afins são pacotes
  separados: entram no lab pelo npm e aparecem como sinks (chamadas a `send`, `proxyaddr`,
  `escapeHtml`… viram `global` pelo `indice.sinks_de_funcao`), mas o código deles não é indexado.
- **Tags**: só a linha 5 tem tags com `v` (v5.0.0…v5.3.0); as tags 4.x não têm prefixo e ficam
  fora de `versoes.tag`/`corpus.prefixo_tag`.
- **Lab** (`lab.modo = projeto_npm`): copia `/alvo` (o código da tag) para `/app` e roda
  `npm install --omit=dev --ignore-scripts --no-package-lock` (o repositório não traz lockfile: as
  dependências saem das faixas semver de hoje). O PoC faz `require('/app')`; `NODE_PATH` é
  `/app/node_modules:/lab/node_modules`.
- **Amostra do lab**: `amostra-lab/` (o express publicado, com `package-lock.json`), instalada no
  build porque o autoteste roda sem rede.
- **Controles**: positivo = `query parser` `extended` aninha `?a[b]=1`; negativo = o parser padrão
  (`simple`) não aninha; harness, rede e trivial carregam o Express primeiro.

Construir (depois do node): `docker build -t batedor-acoplador-express:1 acopladores/express`.
