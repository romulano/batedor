<?php
/**
 * servidor ARQ: sobe `php -S 0.0.0.0:<porta_http>` servindo /poc/ARQ com BATEDOR_WORKERS
 * processos (PHP_CLI_SERVER_WORKERS), no lab da tag. Roda em primeiro plano: o Batedor o sobe
 * como serviço da rede interna do lab e o derruba no fim.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/lab.php';

$ext = extensoes_pedidas();
$arq = arquivo_poc($args[0] ?? null);
$max = (int) campo('lab.max_workers', 1);
$w = (int) (getenv('BATEDOR_WORKERS') ?: 1);
if ($w < 1 || $w > $max) {
    falhar("BATEDOR_WORKERS fora de 1–$max", 2);
}
$porta = (int) campo('lab.porta_http', 8000);
$cmd = array_merge(['php'], args_php($ext), ['-S', '0.0.0.0:' . $porta, $arq]);
$env = array_merge(getenv(), ['PHP_CLI_SERVER_WORKERS' => (string) $w]);
$p = proc_open($cmd, [0 => ['file', '/dev/null', 'r'], 1 => STDOUT, 2 => STDERR], $pipes, DIR_APP, $env);
if (!is_resource($p)) {
    falhar('não consegui iniciar o servidor');
}
exit(proc_close($p));
