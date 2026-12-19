'use strict';
// Controle de HARNESS: o experimento não consegue rodar (módulo que não existe) e diz isso.
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
try {
  require('react');
  require('batedor-modulo-que-nao-existe');
  console.log('CONTROLE_POSITIVO_OK: ' + N);
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e.code || '') + ': ' + e.message.split('\n')[0]);
}
