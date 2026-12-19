<?php
// CONTROLE NEGATIVO do lab do php-src: o mesmo caminho (filho no PHP asan), com código sem
// defeito; o sanitizer NÃO pode acusar. Veredito esperado: REFUTADO_POR_EXECUCAO.
echo "EXECUCAO_NONCE: __NONCE__\n";
if (!function_exists('batedor_filho')) {
    echo "ERRO_HARNESS: a sonda do lab não carregou\n";
    exit(0);
}
$ok = batedor_filho('<?php echo "vivo";');
if ($ok['codigo'] !== 0 || $ok['saida'] !== 'vivo') {
    echo "ERRO_HARNESS: o filho não rodou limpo\n";
    exit(0);
}
echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
$r = batedor_filho('<?php $a = []; for ($i = 0; $i < 5000; $i++) { $a["k$i"] = str_repeat("x", $i % 97); } '
    . 'usort($a, fn($x, $y) => strlen($x) <=> strlen($y)); $s = serialize($a); var_dump(count(unserialize($s)) === 5000);');
if ($r['sanitizer'] !== null || $r['caiu']) {
    echo "EFEITO_OBSERVADO: __NONCE__ o código sem defeito acusou: ", $r['sanitizer'] ?? ('código ' . $r['codigo']), "\n";
} elseif (str_contains($r['saida'], 'bool(true)')) {
    echo "CONTROLE_NEGATIVO_QUIETO: __NONCE__\n";
} else {
    echo "ERRO_HARNESS: o filho não terminou o trabalho: ", substr($r['saida'] . $r['erro'], 0, 300), "\n";
}
