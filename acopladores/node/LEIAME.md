# Acoplador node (linguagem: núcleo JavaScript do Node.js)

Imagem: `batedor-acoplador-node:1` (contrato v1), base `node:24-bookworm-slim`.

- **Alvo**: o JavaScript de `lib/` do repositório `nodejs/node`. O C++ de `src/` e as
  dependências embutidas de `deps/` (llhttp, openssl, undici, zlib…) não são indexados.
- **Parser**: `@babel/parser` 7.28.5 (JSX, Flow, TypeScript), instalado no build por
  `parser/package-lock.json` em `/batedor/parser`; o andador de AST é próprio (`lib/indice.js`).
- **Grafo**: o Batedor liga métodos "Classe::m". Em JavaScript quase tudo é função de módulo,
  então o MÓDULO faz o papel da classe: a função `f` de `lib/fs.js` vira o símbolo
  `lib/fs::f`; `f()` no mesmo arquivo vira chamada `estatico` para `lib/fs::f`, `f()` de nome em
  `indice.sinks_de_funcao` vira `global` (sink) e as demais `variavel/{importado}` (o grafo
  resolve pelo nome). Métodos de classe e de protótipo (`X.prototype.m = function`) são `X::m`.
- **Lab** (`lab.modo = binario_node`): o `preparar-lab` baixa o tarball OFICIAL
  `node-v<versão>-linux-<arq>.tar.xz` do nodejs.org, confere o SHA-256 contra o
  `SHASUMS256.txt` da mesma versão e deixa só `/app/bin/node`. O PoC roda nesse binário (a
  versão da tag), não no node da imagem, e não num build do `/alvo`.
- **Base de framework**: `express` e `react` fazem `FROM batedor-acoplador-node:1` e trocam
  manifesto, amostra, controles e prompts; a biblioteca (`lib/`, `comandos/`, `bin/`) é esta.
  Modos de lab da biblioteca: `binario_node`, `projeto_npm` (copia `/alvo` e roda `npm install
  --omit=dev --ignore-scripts`) e `pacotes_npm` (instala `lab.pacotes_da_tag` na versão da tag).

Construir: `docker build -t batedor-acoplador-node:1 acopladores/node`.
