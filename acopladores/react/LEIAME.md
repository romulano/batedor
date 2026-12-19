# Acoplador react (framework front-end JavaScript)

Imagem: `batedor-acoplador-react:1` (contrato v1), `FROM batedor-acoplador-node:1` (depende: `node`).

- **Alvo**: o lado servidor do `facebook/react`: SSR (`react-dom/server`, Fizz) e React Server
  Components (`react-server`, `react-server-dom-webpack|turbopack|parcel`), mais `react`,
  `react-dom-bindings`, `react-client`, `react-reconciler`, `shared` e `scheduler`
  (`fonte.caminhos`). Devtools, react-native e utilitários de teste ficam fora.
- **Partição**: `packages/` (uma parte por pacote). `__tests__` entram no esqueleto (o contrato
  pede todo arquivo do fonte) mas não no índice (`indice.ignorar`).
- **Parser**: o React usa Flow novo (casts `x as T`, tipos `component(...)`, anotação no `catch`)
  que o `@babel/parser` não conhece; quando o parse normal falha, a biblioteca apaga essa sintaxe
  com espaços (linha/coluna intactas) e tenta de novo. Na v19.3.1 sobram 3 arquivos sem parse
  (tipos condicionais do Flow); eles ficam no esqueleto com ficha por regex.
- **Lab** (`lab.modo = pacotes_npm`): instala `react`, `react-dom` e `react-server-dom-webpack`
  publicados no npm NA VERSÃO DA TAG (`--legacy-peer-deps`: o webpack, peer do pacote RSC, não
  entra). Não é build do `/alvo`. O lado servidor do RSC só carrega com
  `--conditions=react-server`: o PoC roda esse trecho num processo filho (os prompts dizem como).
- **Controles**: positivo = SSR escapa texto e `dangerouslySetInnerHTML` passa HTML cru (efeito
  documentado), e o `decodeReply` do RSC responde num filho com `react-server`; negativo = o mesmo
  HTML como texto sai escapado; harness, rede e trivial carregam o React primeiro.

Construir (depois do node): `docker build -t batedor-acoplador-react:1 acopladores/react`.
