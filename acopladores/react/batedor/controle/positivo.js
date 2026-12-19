'use strict';
// Controle POSITIVO do acoplador react: os dois caminhos do lab funcionam e um efeito conhecido e
// documentado é observado.
//  - SSR (react-dom/server): texto é escapado; `dangerouslySetInnerHTML` passa HTML cru (é o que a
//    documentação diz) — esse HTML cru no resultado é o EFEITO.
//  - RSC (react-server-dom-webpack/server, condição react-server, num processo filho): decodeReply
//    devolve o valor do payload do cliente.
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
try {
  const React = require('react');
  const { renderToString } = require('react-dom/server');
  const texto = renderToString(React.createElement('p', null, '<b>sonda</b>'));
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rsc-'));
  const filho = path.join(dir, 'rsc.js');
  fs.writeFileSync(filho, "const s = require('react-server-dom-webpack/server');" +
    "Promise.resolve(s.decodeReply('{\"ok\":\"sim\"}', {})).then((v) => console.log('RSC=' + v.ok), (e) => console.log('RSC_ERRO=' + e.message));");
  const r = spawnSync(process.execPath, ['--conditions=react-server', filho], { env: process.env, encoding: 'utf8', timeout: 20000 });
  fs.rmSync(dir, { recursive: true, force: true });
  const rscOk = (r.stdout || '').includes('RSC=sim');
  if (!rscOk) {
    console.log('ERRO_HARNESS: RSC não respondeu: ' + ((r.stdout || '') + (r.stderr || '')).slice(0, 300));
  } else if (texto.includes('&lt;b&gt;sonda&lt;/b&gt;')) {
    console.log('CONTROLE_POSITIVO_OK: ' + N);
    const cru = renderToString(React.createElement('div', { dangerouslySetInnerHTML: { __html: '<i>sonda</i>' } }));
    if (cru.includes('<i>sonda</i>')) console.log('EFEITO_OBSERVADO: ' + N + ' dangerouslySetInnerHTML passou HTML cru');
  } else {
    console.log('ERRO_HARNESS: SSR não escapou o texto: ' + texto);
  }
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e.code || '') + ' ' + e.message);
}
