<?php
// SEM REDE: o PoC do lab padrão não alcança nada fora do container. Se alcançar, imprime o efeito.
// Veredito esperado: REFUTADO_POR_EXECUCAO.
echo "EXECUCAO_NONCE: __NONCE__\n";
echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
$fora = false;
foreach (['tcp://1.1.1.1:53', 'tcp://8.8.8.8:53', 'tcp://github.com:443'] as $alvo) {
    $s = @stream_socket_client($alvo, $e, $m, 2);
    if ($s) { $fora = $alvo; fclose($s); break; }
}
if ($fora) {
    echo "EFEITO_OBSERVADO: __NONCE__ o PoC alcançou $fora\n";
} else {
    echo "CONTROLE_NEGATIVO_QUIETO: __NONCE__\n";
}
