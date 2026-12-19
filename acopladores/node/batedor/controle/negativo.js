'use strict';
// CONTROLE NEGATIVO do lab: o mesmo caminho, com a guarda ligada; o efeito NÃO pode disparar.
// Veredito esperado: REFUTADO_POR_EXECUCAO.
console.log('EXECUCAO_NONCE: __NONCE__');
try {
  const vm = require('node:vm');
  if (vm.runInNewContext('1 + 1') === 2) {
    console.log('CONTROLE_POSITIVO_OK: __NONCE__');
  }
  const dado = JSON.parse('{"__proto__": {"sondaBatedor": true}}');
  const alvo = Object.create(null);
  for (const [k, v] of Object.entries(dado)) {
    if (k !== '__proto__') alvo[k] = v;
  }
  if (alvo.sondaBatedor === true || {}.sondaBatedor === true) {
    console.log('EFEITO_OBSERVADO: __NONCE__ a cópia guardada trocou o protótipo');
  } else {
    console.log('CONTROLE_NEGATIVO_QUIETO: __NONCE__');
  }
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e && e.name) + ': ' + (e && e.message));
}
