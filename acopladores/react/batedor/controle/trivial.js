'use strict';
// Controle TRIVIAL (estabilidade): carrega o React e renderiza um elemento no servidor.
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
const React = require('react');
const { renderToString } = require('react-dom/server');
if (renderToString(React.createElement('p', null, 'ok')) === '<p>ok</p>') console.log('CONTROLE_POSITIVO_OK: ' + N);
