'use strict';
// CONTROLE POSITIVO do lab: o efeito TEM de disparar. Prova que o node do lab roda o PoC e que os
// marcadores com o nonce chegam ao Batedor. Veredito esperado: COMPROVADO.
console.log('EXECUCAO_NONCE: __NONCE__');
try {
  const vm = require('node:vm');
  if (vm.runInNewContext('1 + 1') === 2) {
    console.log('CONTROLE_POSITIVO_OK: __NONCE__');
  }
  // Object.assign copia a chave "__proto__" de um JSON como SETTER: troca o protótipo do alvo.
  const alvo = Object.assign({}, JSON.parse('{"__proto__": {"sondaBatedor": true}}'));
  if (alvo.sondaBatedor === true) {
    console.log('EFEITO_OBSERVADO: __NONCE__ Object.assign trocou o protótipo pelo "__proto__" do JSON');
  }
} catch (e) {
  console.log('ERRO_HARNESS: ' + (e && e.name) + ': ' + (e && e.message));
}
