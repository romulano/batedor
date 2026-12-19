<?php
/**
 * preparar-lab (php-src): compila a tag (/alvo, só leitura) em duas variantes e instala em
 * /saida/app/{asan,padrao}. Não baixa nada: o código é o da tag e as bibliotecas vêm da imagem.
 * É a etapa demorada do acoplador (minutos por variante); o Batedor guarda o lab por tag e só
 * refaz quando a imagem muda.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/labc.php';

if (($args[0] ?? '') === 'extra') {
    falhar('o php-src não instala pacotes extras: o lab sob medida não se aplica', 3);
}
$saida = dir_saida();
$alvo = dir_alvo();
$versao = versao_da_tag();
$tempo = max(600, (int) (getenv('BATEDOR_TEMPO') ?: 5400));
if (!is_file($alvo . '/main/php_version.h') || !is_dir($alvo . '/Zend')) {
    falhar('o código da tag não parece o php-src (falta main/php_version.h ou Zend/)');
}
$t0 = microtime(true);
$fonte = $saida . '/fonte';
$raiz = $saida . '/raiz';
apagar_arvore($fonte);
apagar_arvore($raiz);
apagar_arvore($saida . '/app');
// cp preserva o modo (buildconf, configure e scripts de build precisam do bit de execução)
@mkdir($fonte, 0o750, true);
[$c, $s] = rodar(['cp', '-R', '--preserve=mode,timestamps', $alvo . '/.', $fonte . '/'], null, [], 600);
if ($c !== 0) {
    falhar('não consegui copiar o código da tag: ' . fim_texto($s, 400));
}
$jobs = (string) max(1, min(4, (int) (getenv('BATEDOR_JOBS') ?: 2)));
$log = [];
foreach (['asan', 'padrao'] as $v) {
    $resto = (int) ($tempo - (microtime(true) - $t0));
    if ($resto < 60) {
        responder(['estado' => 'falhou', 'onde' => "compilar $v", 'saida' => 'acabou o tempo de preparo'], 1);
    }
    [$c, $s] = rodar(['bash', raiz_acoplador() . '/lib/compilar.sh', $fonte, $v, $raiz], null,
        ['BATEDOR_JOBS' => $jobs, 'TMPDIR' => '/tmp'], $resto);
    $log[$v] = fim_texto($s, 600);
    if ($c !== 0) {
        responder(['estado' => 'falhou', 'onde' => "compilar $v (código $c)", 'saida' => fim_texto($s, 1500)], 1);
    }
}
apagar_arvore($fonte);
if (!rename($raiz . '/app', $saida . '/app')) {
    falhar('não consegui mover a instalação para /saida/app');
}
apagar_arvore($raiz);
// conferência fora do lugar final: o binário roda de /saida/app (a extensão compartilhada só
// carrega de /app, mas versão e extensões estáticas já dizem se a compilação é a da tag)
$asan = sondar_php($saida . '/app/asan/bin/php');
$padrao = sondar_php($saida . '/app/padrao/bin/php');
if (($asan['versao'] ?? '') !== $versao || ($padrao['versao'] ?? '') !== $versao) {
    responder(['estado' => 'falhou', 'onde' => 'conferência da versão compilada',
        'saida' => json_encode(['tag' => $versao, 'asan' => $asan, 'padrao' => $padrao], FLAGS_JSON)], 1);
}
[, $gcc] = rodar(['gcc', '-dumpfullversion'], null, [], 30);
$runtime = sprintf('php-src %s compilado (asan+padrao, gcc %s)', $versao, trim($gcc));
$info = ['runtime' => $runtime, 'versao' => $versao, 'tag' => getenv('BATEDOR_TAG') ?: '', 'gcc' => trim($gcc),
    'extensoes' => $asan['extensoes'] ?? [], 'debug_asan' => (bool) ($asan['debug'] ?? false),
    'configure' => ['asan' => @file($saida . '/app/asan/configure.txt', FILE_IGNORE_NEW_LINES) ?: [],
        'padrao' => @file($saida . '/app/padrao/configure.txt', FILE_IGNORE_NEW_LINES) ?: []],
    'segundos' => round(microtime(true) - $t0)];
gravar($saida . '/app/lab.json', json_encode($info, FLAGS_JSON | JSON_PRETTY_PRINT));
$inst = ['php-src' => $versao];
foreach ($info['extensoes'] as $e) {
    $inst['ext-' . strtolower((string) $e)] = $versao;
}
ksort($inst);
gravar($saida . '/instalados.json', json_encode($inst, FLAGS_JSON | JSON_PRETTY_PRINT));
responder(['estado' => 'pronto', 'tag' => $info['tag'], 'versao' => $versao, 'runtime' => $runtime,
    'autoload' => sprintf('asan %s (debug=%s), padrao %s; %d extensões', $asan['versao'], $info['debug_asan'] ? 'sim' : 'não',
        $padrao['versao'], count($info['extensoes'])),
    'pacotes' => count($inst), 'segundos' => $info['segundos']]);
