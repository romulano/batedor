'use strict';
// Controle POSITIVO do acoplador express: um efeito conhecido e documentado tem de ser observado.
// Com `query parser` = 'extended' (qs), `?a[b]=1` vira objeto aninhado — o harness tem de ver isso.
const http = require('node:http');
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
try {
  const express = require('/app');
  const app = express();
  app.set('query parser', 'extended');
  app.get('/q', (req, res) => res.json({ tipo: typeof req.query.a, b: req.query.a && req.query.a.b }));
  const srv = app.listen(0, '127.0.0.1', () => {
    const { port } = srv.address();
    http.get({ host: '127.0.0.1', port, path: '/ok' }, (r0) => {
      r0.resume();
      if (r0.statusCode === 404) console.log('CONTROLE_POSITIVO_OK: ' + N);
      http.get({ host: '127.0.0.1', port, path: '/q?a[b]=1' }, (r) => {
        let corpo = '';
        r.on('data', (d) => { corpo += d; });
        r.on('end', () => {
          const j = JSON.parse(corpo);
          if (j.tipo === 'object' && j.b === '1') console.log('EFEITO_OBSERVADO: ' + N + ' query extended gerou objeto aninhado');
          srv.close();
        });
      });
    });
  });
  setTimeout(() => { console.log('ERRO_HARNESS: tempo esgotado'); process.exit(0); }, 20000).unref();
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e.code || '') + ' ' + e.message);
}
