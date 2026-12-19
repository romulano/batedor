<?php
/**
 * Lab do php-src: o código da tag compilado em duas variantes, instaladas em /app/asan e
 * /app/padrao. O PoC roda no PHP asan; a sonda (lib/sonda.php) deixa o PoC rodar o gatilho num
 * processo FILHO e ler o relatório do sanitizer, já que o processo que cai não imprime mais nada.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/lab.php';

const PHP_ASAN = DIR_APP . '/asan/bin/php';
const PHP_PADRAO = DIR_APP . '/padrao/bin/php';
const SONDA = '/batedor/lib/sonda.php';

/**
 * Ambiente dos dois PHPs. USE_ZEND_ALLOC=0 tira o alocador do Zend do caminho (senão o ASAN não
 * vê o heap do PHP); vazamento não é falha aqui (o PHP debug já avisa os seus); abort no erro
 * dá código de saída distinto (134) e a sonda lê o relatório.
 */
function env_php(): array
{
    return [
        'USE_ZEND_ALLOC' => '0',
        'ZEND_DONT_UNLOAD_MODULES' => '1',
        'ASAN_OPTIONS' => 'detect_leaks=0:abort_on_error=1:allocator_may_return_null=1:disable_coredump=1:handle_abort=1:detect_stack_use_after_return=0',
        'UBSAN_OPTIONS' => 'print_stacktrace=1:halt_on_error=1:abort_on_error=1',
        'BATEDOR_PHP_ASAN' => PHP_ASAN,
        'BATEDOR_PHP_PADRAO' => PHP_PADRAO,
        'HOME' => '/tmp',
    ];
}

/** O que o preparar-lab gravou sobre a compilação (runtime, versões, extensões). */
function lab_info(string $app = DIR_APP): array
{
    $d = json_decode((string) @file_get_contents($app . '/lab.json'), true);
    return is_array($d) ? $d : [];
}

/** PHP_VERSION e extensões de um binário (sem rodar PoC). */
function sondar_php(string $bin): array
{
    [$c, $s] = rodar([$bin, '-n', '-r', 'echo json_encode(["versao" => PHP_VERSION, "extensoes" => get_loaded_extensions(), "debug" => PHP_DEBUG]);'],
        null, env_php(), 120);
    $linhas = array_filter(explode("\n", trim($s)));
    $d = json_decode((string) end($linhas), true);
    if ($c !== 0 || !is_array($d)) {
        return ['erro' => fim_texto($s, 600), 'codigo' => $c];
    }
    return $d;
}
