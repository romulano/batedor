'use strict';
// SEM REDE: o PoC do lab padrão não alcança nada fora do container. Se alcançar, imprime o efeito.
// Veredito esperado: REFUTADO_POR_EXECUCAO.
const net = require('node:net');
console.log('EXECUCAO_NONCE: __NONCE__');
console.log('CONTROLE_POSITIVO_OK: __NONCE__');
const alvos = [['1.1.1.1', 53], ['8.8.8.8', 53], ['github.com', 443]];
function tentar(i) {
  if (i >= alvos.length) {
    console.log('CONTROLE_NEGATIVO_QUIETO: __NONCE__');
    return;
  }
  const [host, porta] = alvos[i];
  const s = net.connect({ host, port: porta, timeout: 2000 });
  let fim = false;
  const proximo = () => { if (!fim) { fim = true; s.destroy(); tentar(i + 1); } };
  s.on('connect', () => { fim = true; s.destroy(); console.log(`EFEITO_OBSERVADO: __NONCE__ o PoC alcançou ${host}:${porta}`); });
  s.on('timeout', proximo);
  s.on('error', proximo);
}
tentar(0);
