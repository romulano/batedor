<?php
/**
 * Sonda do lab do php-src: carregada antes do PoC (auto_prepend_file). O PoC é um script PHP que
 * roda no PHP asan da tag; o GATILHO de uma falha de memória derruba o processo, então ele roda
 * num processo filho, e o pai lê o código de saída e o relatório do sanitizer.
 *
 *   $r = batedor_filho('<?php ... gatilho ...');            // PHP asan (padrão)
 *   $r = batedor_filho($codigo, ['-d', 'opcache.enable_cli=1'], 'padrao', 60);
 *   $r['codigo']     código de saída (134 = abort do sanitizer, 139 = SIGSEGV, 124 = tempo)
 *   $r['saida']      stdout (até 20 kB)       $r['erro']  stderr (até 20 kB)
 *   $r['sanitizer']  primeira linha do relatório (ex.: "AddressSanitizer: heap-use-after-free")
 *                    ou null — só conta relatório do PRÓPRIO filho (pid conferido)
 *   $r['quadro']     primeiro quadro da pilha no código do PHP (ex.: "zend_hash.c:123 in zend_hash_find")
 *   $r['caiu']       true se o filho morreu por sinal ou pelo sanitizer
 */
declare(strict_types=1);

function batedor_filho(string $codigo, array $args = [], string $variante = 'asan', int $tempo = 60): array
{
    static $n = 0;
    $n++;
    $bin = $variante === 'padrao' ? (getenv('BATEDOR_PHP_PADRAO') ?: '/app/padrao/bin/php') : (getenv('BATEDOR_PHP_ASAN') ?: PHP_BINARY);
    $dir = is_writable('/poc') ? '/poc' : sys_get_temp_dir();
    $arq = sprintf('%s/filho-%d-%d.php', $dir, getmypid(), $n);
    file_put_contents($arq, $codigo);
    $cmd = array_merge(['timeout', '-k', '3', (string) max(1, min(300, $tempo)), $bin, '-n'], array_map('strval', $args), [$arq]);
    $p = proc_open($cmd, [0 => ['file', '/dev/null', 'r'], 1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes, $dir);
    if (!is_resource($p)) {
        return ['codigo' => -1, 'saida' => '', 'erro' => 'não consegui iniciar o filho', 'sanitizer' => null, 'quadro' => null, 'caiu' => false];
    }
    $pid = (int) (proc_get_status($p)['pid'] ?? 0);
    stream_set_blocking($pipes[1], false);
    stream_set_blocking($pipes[2], false);
    $out = $err = '';
    while (true) {
        $r = [$pipes[1], $pipes[2]];
        $w = $e = null;
        if (@stream_select($r, $w, $e, 1) === false) {
            break;
        }
        foreach ($r as $s) {
            $buf = (string) fread($s, 65536);
            if ($s === $pipes[1]) {
                $out .= strlen($out) < 1 << 20 ? $buf : '';
            } else {
                $err .= strlen($err) < 1 << 20 ? $buf : '';
            }
        }
        if (feof($pipes[1]) && feof($pipes[2])) {
            break;
        }
    }
    fclose($pipes[1]);
    fclose($pipes[2]);
    $codigo = proc_close($p);
    $san = batedor_sanitizer($err, $pid);
    return [
        'codigo' => $codigo,
        'saida' => substr($out, 0, 20000),
        'erro' => substr($err, 0, 20000),
        'sanitizer' => $san,
        'quadro' => batedor_quadro($err),
        'caiu' => $san !== null || $codigo === 134 || $codigo === 139 || $codigo === 136 || $codigo === 135,
    ];
}

/**
 * Primeira linha do relatório do sanitizer do processo $pid (o timeout fica entre o pai e o
 * filho, então o pid do relatório pode ser o do neto: aceita qualquer pid ≥ o do timeout).
 */
function batedor_sanitizer(string $stderr, int $pid = 0): ?string
{
    if (preg_match('/^==(\d+)==ERROR: (AddressSanitizer: [^\n]+)/m', $stderr, $m) && (int) $m[1] >= $pid
        && str_contains($stderr, 'SUMMARY: AddressSanitizer')) {
        return trim($m[2]);
    }
    if (preg_match('/^(\S+\.(?:c|h):\d+:\d+: runtime error: [^\n]+)/m', $stderr, $m)) {
        return 'UndefinedBehaviorSanitizer: ' . trim($m[1]);
    }
    if (preg_match('/^(\S+: \S+\.(?:c|h):\d+: [^\n]*Assertion `[^\n]+)/m', $stderr, $m)) {
        return 'assertiva do PHP debug: ' . trim($m[1]);
    }
    return null;
}

/** Primeiro quadro da pilha que está no código do PHP (Zend/, main/, ext/, sapi/). */
function batedor_quadro(string $stderr): ?string
{
    if (preg_match('~^\s*#\d+ 0x[0-9a-f]+ in (\S+) \S*?((?:Zend|main|ext|sapi)/[\w/.-]+\.[ch]:\d+)~m', $stderr, $m)) {
        return $m[2] . ' in ' . $m[1];
    }
    return null;
}
