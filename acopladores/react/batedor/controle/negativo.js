'use strict';
// Controle NEGATIVO: o mesmo HTML como TEXTO (filho comum) sai escapado — nada cru no resultado.
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
try {
  const React = require('react');
  const { renderToString } = require('react-dom/server');
  const ok = renderToString(React.createElement('p', null, 'inofensivo'));
  if (ok.includes('inofensivo')) console.log('CONTROLE_POSITIVO_OK: ' + N);
  const saida = renderToString(React.createElement('div', null, '<i>sonda</i>'));
  if (saida.includes('<i>sonda</i>')) console.log('EFEITO_OBSERVADO: ' + N + ' texto saiu cru: ' + saida);
  else console.log('CONTROLE_NEGATIVO_QUIETO: ' + N);
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e.code || '') + ' ' + e.message);
}
