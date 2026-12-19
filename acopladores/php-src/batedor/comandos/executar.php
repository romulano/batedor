<?php
/**
 * executar ARQ (php-src): roda o PoC /poc/ARQ no PHP asan da tag (/app/asan), com a sonda
 * carregada antes (batedor_filho). A saída passa direto; o código de saída é o do PoC (124 =
 * estourou BATEDOR_TEMPO). Sem rede: quem monta o container é o Batedor.
 *
 * executar --conferir: runtime (o que o preparar-lab gravou), extensões e PHP_VERSION do binário
 * que roda o PoC, para o Batedor conferir que o lab é o da rodada.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/labc.php';

if (trim((string) getenv('BATEDOR_EXTENSOES')) !== '') {
    falhar('o lab do php-src não tem catálogo de extensões (as do lab já vêm ligadas)', 2);
}
if (($args[0] ?? '') === '--conferir') {
    $d = sondar_php(PHP_ASAN);
    if (isset($d['erro'])) {
        falhar('conferência falhou: ' . $d['erro']);
    }
    responder(['runtime' => (string) (lab_info()['runtime'] ?? ''), 'extensoes' => $d['extensoes'],
        'versao' => $d['versao'], 'de' => PHP_ASAN, 'padrao' => sondar_php(PHP_PADRAO)['versao'] ?? null]);
}
$arq = arquivo_poc($args[0] ?? null);
$tempo = max(1, min(3600, (int) (getenv('BATEDOR_TEMPO') ?: 120)));
$cmd = ['timeout', '-k', '5', (string) $tempo, PHP_ASAN, '-n', '-d', 'memory_limit=1G', '-d', 'display_errors=1',
    '-d', 'error_reporting=-1', '-d', 'auto_prepend_file=' . SONDA, $arq];
$p = proc_open($cmd, [0 => ['file', '/dev/null', 'r'], 1 => STDOUT, 2 => STDERR], $pipes, DIR_POC, array_merge(getenv(), env_php()));
if (!is_resource($p)) {
    falhar('não consegui iniciar o PHP do PoC');
}
exit(proc_close($p));
