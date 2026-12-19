<?php
/**
 * Autoteste (php-src): indexa e marca o alcance da AMOSTRA (C), monta o lab da amostra a partir
 * do PHP asan compilado no build da imagem (mesmo script das tags) e copia controles e prompts.
 * Quem roda os controles no sandbox e confere tudo é o Batedor.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/c.php';
require_once raiz_acoplador() . '/lib/labc.php';

$saida = dir_saida();
$amostra = raiz_acoplador() . '/amostra';
$verificacoes = [];
$ok = static function (string $nome, bool $passou, string $detalhe) use (&$verificacoes): void {
    $verificacoes[] = ['nome' => $nome, 'resultado' => $passou ? 'passou' : 'reprovou', 'detalhe' => $detalhe];
};

$ruins = [];
foreach ((array) campo('mapa.sinais', []) as $nome => $p) {
    if (@preg_match(rx_manifesto((string) $p), '') === false) {
        $ruins[] = "sinal $nome";
    }
}
foreach ((array) campo('mapa.sinks', []) as $i => $s) {
    if (@preg_match(rx_manifesto((string) ($s['regex'] ?? '')), '') === false) {
        $ruins[] = "sink $i";
    }
}
if (@preg_match(rx_manifesto((string) campo('alcance.referencia', '')), '') === false) {
    $ruins[] = 'alcance.referencia';
}
$ok('regex_do_manifesto', $ruins === [], $ruins === [] ? 'todos compilam (PCRE /u)' : 'não compilam: ' . implode(', ', $ruins));

$r = indexar_c($amostra, $saida);
$ok('indexar_amostra', $r['erros'] === 0 && $r['no_esqueleto'] > 0 && $r['simbolos'] > 0,
    sprintf('%d arquivos no esqueleto, %d símbolos, %d chamadas, %d erros', $r['no_esqueleto'], $r['simbolos'], $r['chamadas'], $r['erros']));
$a = alcance_c($amostra);
gravar($saida . '/alcance.json', json_encode($a, FLAGS_JSON));
$ok('alcance_amostra', $a['marcas'] !== [], count($a['marcas']) . ' marcas');

// lab da amostra: o PHP asan compilado no build da imagem (mesmo compilar.sh das tags)
$origem = raiz_acoplador() . '/lab-amostra/app';
$app = $saida . '/lab-amostra/app';
apagar_arvore($saida . '/lab-amostra');
if (!is_file($origem . '/asan/bin/php')) {
    $ok('lab_amostra', false, 'a imagem não traz o PHP asan da amostra em ' . $origem);
} else {
    @mkdir($app, 0o750, true);
    [$c, $s] = rodar(['cp', '-R', '--preserve=mode', $origem . '/.', $app . '/'], null, [], 300);
    $n = $c === 0 ? (int) trim((string) shell_exec('find ' . escapeshellarg($app) . ' -type f | wc -l')) : 0;
    $d = sondar_php($app . '/asan/bin/php');
    $okL = isset($d['versao']) && !empty($d['debug']);
    $ok('lab_amostra', $okL, $okL ? sprintf('PHP %s asan (debug), %d arquivos', $d['versao'], $n) : 'o PHP da amostra não roda: ' . json_encode($d));
    // a amostra só tem a variante asan (os controles não usam a padrao)
    gravar($app . '/lab.json', json_encode(['runtime' => '', 'versao' => $d['versao'] ?? '', 'amostra' => true], FLAGS_JSON));
    gravar($saida . '/lab-amostra/instalados.json', json_encode(['php-src' => $d['versao'] ?? ''], FLAGS_JSON));
}
@mkdir($saida . '/controle', 0o750, true);
$faltam = [];
foreach ((array) campo('lab.controles', []) as $nome => $rel) {
    $orig = raiz_acoplador() . '/' . $rel;
    if (!is_file($orig) || !copy($orig, $saida . '/controle/' . basename((string) $rel))) {
        $faltam[] = $nome;
    }
}
$ok('controles_presentes', $faltam === [], $faltam === [] ? count((array) campo('lab.controles', [])) . ' controles' : 'faltam: ' . implode(', ', $faltam));

$prompts = (array) campo('prompts', []);
@mkdir($saida . '/prompts', 0o750, true);
$faltam = [];
foreach ($prompts as $chave => $rel) {
    $orig = raiz_acoplador() . '/' . $rel;
    if (!preg_match('/^[a-z_]+\.[a-z_]+$/', (string) $chave) || !is_file($orig)
        || !copy($orig, $saida . '/prompts/' . $chave . '.txt')) {
        $faltam[] = (string) $chave;
    }
}
$ok('prompts_presentes', $faltam === [], $faltam === [] ? count($prompts) . ' prompts' : 'faltam: ' . implode(', ', $faltam));
if (is_file($amostra . '/esperado.json')) {
    gravar($saida . '/esperado.json', (string) file_get_contents($amostra . '/esperado.json'));
}
$passou = !in_array('reprovou', array_column($verificacoes, 'resultado'), true);
responder(['verificacoes' => $verificacoes, 'passou' => $passou], $passou ? 0 : 1);
