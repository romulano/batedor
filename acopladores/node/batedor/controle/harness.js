'use strict';
// ERRO DE HARNESS: o experimento quebra antes de exercitar o ponto. O Batedor tem de classificar
// como INVALIDO (nunca como "não tem falha").
console.log('EXECUCAO_NONCE: __NONCE__');
try {
  require('batedor-modulo-que-nao-existe');
  console.log('CONTROLE_POSITIVO_OK: __NONCE__');
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e && e.code) + ': ' + String(e && e.message).split('\n')[0]);
}
