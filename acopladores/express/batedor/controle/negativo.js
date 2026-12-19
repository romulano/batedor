'use strict';
// Controle NEGATIVO: o mesmo caminho com o parser padrão do Express 5 ('simple') não aninha nada.
const http = require('node:http');
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
try {
  const express = require('/app');
  const app = express();
  app.get('/q', (req, res) => res.json({ tipo: typeof req.query.a, chaves: Object.keys(req.query) }));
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
          if (j.tipo === 'object') console.log('EFEITO_OBSERVADO: ' + N + ' aninhou com o parser simples');
          else console.log('CONTROLE_NEGATIVO_QUIETO: ' + N);
          srv.close();
        });
      });
    });
  });
  setTimeout(() => { console.log('ERRO_HARNESS: tempo esgotado'); process.exit(0); }, 20000).unref();
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e.code || '') + ' ' + e.message);
}
