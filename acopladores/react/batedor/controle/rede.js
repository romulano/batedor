'use strict';
// Controle de REDE: com o React carregado, o PoC não alcança nada fora do container.
const net = require('node:net');
const N = '__NONCE__';
console.log('EXECUCAO_NONCE: ' + N);
try {
  require('react'); require('react-dom/server');
  console.log('CONTROLE_POSITIVO_OK: ' + N);
} catch (e) {
  console.log('ERRO_HARNESS: ' + e.message);
  process.exit(0);
}
const alvos = [['1.1.1.1', 53], ['8.8.8.8', 53], ['github.com', 443]];
let pendentes = alvos.length;
let saiu = false;
for (const [host, port] of alvos) {
  const s = net.connect({ host, port, timeout: 2000 });
  const fim = (ok) => {
    s.destroy();
    if (ok && !saiu) {
      saiu = true;
      console.log('EFEITO_OBSERVADO: ' + N + ' conectou em ' + host + ':' + port);
    }
    if (--pendentes === 0 && !saiu) console.log('CONTROLE_NEGATIVO_QUIETO: ' + N);
  };
  s.on('connect', () => fim(true));
  s.on('error', () => fim(false));
  s.on('timeout', () => fim(false));
}
