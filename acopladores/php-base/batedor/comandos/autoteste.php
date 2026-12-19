<?php
/**
 * Autoteste de conformidade (parte ferramenta): roda os comandos declarados sobre a AMOSTRA que a
 * própria imagem traz e grava as saídas em /saida, junto com o que a amostra deve produzir
 * (amostra/esperado.json). O Batedor confere o formato e compara com o esperado; aqui só se
 * garante que cada comando roda e que os regex do manifesto compilam.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/esqueleto.php';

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
foreach (['alcance.referencia', 'alcance.fim_do_metodo'] as $c) {
    if (campo($c) !== null && @preg_match(rx_manifesto((string) campo($c)), '') === false) {
        $ruins[] = $c;
    }
}
$ok('regex_do_manifesto', $ruins === [], $ruins === [] ? 'todos compilam (PCRE /u)' : 'não compilam: ' . implode(', ', $ruins));

$declarados = (array) campo('comandos', []);
if (in_array('indexar', $declarados, true)) {
    require_once raiz_acoplador() . '/lib/indice.php';
    $r = indexar($amostra, $saida);
    $ok('indexar_amostra', $r['erros'] === 0 && $r['no_esqueleto'] > 0,
        sprintf('%d arquivos no esqueleto, %d símbolos, %d chamadas, %d erros', $r['no_esqueleto'], $r['simbolos'], $r['chamadas'], $r['erros']));
}
if (in_array('alcance', $declarados, true)) {
    require_once raiz_acoplador() . '/lib/alcance.php';
    $a = alcance($amostra);
    gravar($saida . '/alcance.json', json_encode($a, FLAGS_JSON));
    $ok('alcance_amostra', $a['marcas'] !== [], count($a['marcas']) . ' marcas');
}
if (in_array('preparar-lab', $declarados, true)) {
    // Lab da AMOSTRA, sem rede: o autoload vem de `composer dump-autoload` (a amostra não tem
    // dependências). Os PoCs de controle vão para /saida/controle; quem os roda pelo comando
    // `executar` — no sandbox de verdade, sem rede — e julga pela tabela é o Batedor.
    require_once raiz_acoplador() . '/lib/lab.php';
    $app = $saida . '/lab-amostra/app';
    apagar_arvore($saida . '/lab-amostra');
    copiar_arvore($amostra, $app);
    [$c, $s] = rodar(['composer', 'dump-autoload', '--no-scripts', '--no-plugins'], $app, env_composer(), 300);
    apagar_arvore('/tmp/composer');
    [$okA, $conf] = $c === 0 ? conferir_autoload($app) : [false, fim_texto($s, 500)];
    $ok('lab_amostra', $okA, $okA ? $conf : 'autoload da amostra não carrega: ' . $conf);
    gravar($saida . '/lab-amostra/instalados.json', json_encode(instalados($app, '0.0.0'), FLAGS_JSON));
    @mkdir($saida . '/controle', 0o750, true);
    $faltam = [];
    foreach ((array) campo('lab.controles', []) as $nome => $rel) {
        $orig = raiz_acoplador() . '/' . $rel;
        if (!is_file($orig) || !copy($orig, $saida . '/controle/' . basename($rel))) {
            $faltam[] = $nome;
        }
    }
    $ok('controles_presentes', $faltam === [], $faltam === [] ? count((array) campo('lab.controles', [])) . ' controles' : 'faltam: ' . implode(', ', $faltam));
}
// Prompts do acoplador (F5): copiados para /saida/prompts/<chave>.txt; quem confere os
// marcadores {{...}} e os campos de resposta é o Batedor.
$prompts = (array) campo('prompts', []);
if ($prompts !== []) {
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
}
$esperado = $amostra . '/esperado.json';
if (is_file($esperado)) {
    gravar($saida . '/esperado.json', (string) file_get_contents($esperado));
}
$passou = !in_array('reprovou', array_column($verificacoes, 'resultado'), true);
responder(['verificacoes' => $verificacoes, 'passou' => $passou], $passou ? 0 : 1);
