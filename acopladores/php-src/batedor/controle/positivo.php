<?php
// CONTROLE POSITIVO do lab do php-src: o efeito TEM de disparar, e quem o mede é o sanitizer do
// PHP asan, lido pela sonda no processo filho. Prova a cadeia inteira: o filho roda, cai, o
// relatório chega, o pid confere e os marcadores saem. Veredito esperado: COMPROVADO.
echo "EXECUCAO_NONCE: __NONCE__\n";
if (!function_exists('batedor_filho')) {
    echo "ERRO_HARNESS: a sonda do lab não carregou\n";
    exit(0);
}
$ok = batedor_filho('<?php echo "vivo";');
if ($ok['codigo'] !== 0 || $ok['saida'] !== 'vivo' || $ok['sanitizer'] !== null) {
    echo "ERRO_HARNESS: o filho não rodou limpo: ", json_encode([$ok['codigo'], $ok['saida'], substr($ok['erro'], 0, 300)]), "\n";
    exit(0);
}
echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
// zend_test_crash() (extensão de teste do próprio php-src, compilada só para o controle) lê um
// ponteiro inválido; nas versões sem ela, o filho manda SIGSEGV a si mesmo.
$gatilho = '<?php if (function_exists("zend_test_crash")) { zend_test_crash(); } else { posix_kill(posix_getpid(), 11); sleep(5); }';
$r = batedor_filho($gatilho, ['-d', 'extension=zend_test']);
if ($r['sanitizer'] !== null) {
    echo "EFEITO_OBSERVADO: __NONCE__ ", $r['sanitizer'], " em ", $r['quadro'] ?? '(sem quadro do PHP)', "\n";
} else {
    echo "o gatilho não acusou: código ", $r['codigo'], "; ", substr($r['erro'], 0, 400), "\n";
}
