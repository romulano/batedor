# Acoplador node (linguagem: o núcleo JavaScript do Node.js, nodejs/node). Traz o Node.js 24, o
# @babel/parser (JSX, Flow, TypeScript) e a biblioteca do contrato v1 em JavaScript (indexador,
# esqueleto, alcance declarativo e os três modos de lab) que os acopladores de framework JS
# (express, react) reaproveitam com FROM.
FROM node:24-bookworm-slim AS parser
WORKDIR /parser
COPY batedor/parser/package.json batedor/parser/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund

FROM node:24-bookworm-slim
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="node"
# xz: o lab binario_node extrai o tarball oficial (.tar.xz) do nodejs.org.
RUN set -eux; apt-get update; apt-get install -y --no-install-recommends xz-utils ca-certificates; \
    rm -rf /var/lib/apt/lists/*
COPY --from=parser /parser/node_modules /batedor/parser/node_modules
COPY batedor/ /batedor/
RUN chmod 755 /batedor/bin/acoplador \
 && node --check /batedor/bin/acoplador \
 && for f in /batedor/lib/*.js /batedor/comandos/*.js; do node --check "$f"; done \
 && rm -f /batedor/parser/package-lock.json
ENTRYPOINT ["/batedor/bin/acoplador"]
