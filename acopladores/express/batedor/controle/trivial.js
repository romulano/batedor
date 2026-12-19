'use strict';
// Controle TRIVIAL (estabilidade): carrega o Express, monta uma aplicação e não faz nada perigoso.
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
const express = require('/app');
const app = express();
app.get('/', (req, res) => res.send('ok'));
if (typeof app.handle === 'function') console.log('CONTROLE_POSITIVO_OK: ' + N);
