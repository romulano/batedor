<?php
/**
 * preparar-lab: monta o lab de UMA tag — copia o código (/alvo, só leitura) para /saida/app e
 * instala as dependências SEM as de desenvolvimento. Única etapa do lab com rede.
 *
 * Duas coisas que um framework exige e uma aplicação não (medido no antigo):
 *  1. COMPOSER_ROOT_VERSION — o repositório do framework não traz versão no composer.json; sem
 *     isso o composer o trata como 1.0.0 e as dependências conflitam com ele mesmo;
 *  2. --no-dev — testbench, phpunit e companhia não entram num PoC.
 * Depois, o portão de plataforma: o vendor tem de CARREGAR neste PHP (AUTOLOAD_OK).
 *
 * `preparar-lab extra`: instala até N pacotes pedidos pelo lab sob medida numa pasta À PARTE
 * (/saida/vendor), com tudo o que o lab da tag já traz declarado como `provide` — o composer não
 * reinstala nem troca nada do framework sob teste. Pacotes em BATEDOR_PACOTES (JSON nome→versão).
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/lab.php';

$saida = dir_saida();
$versao = versao_da_tag();
$tempo = max(60, (int) (getenv('BATEDOR_TEMPO') ?: 2400));

if (($args[0] ?? '') === 'extra') {
    if (!is_file(DIR_APP . '/vendor/autoload.php')) {
        falhar('lab da tag ausente em /app');
    }
    $pacotes = json_decode((string) getenv('BATEDOR_PACOTES'), true);
    if (!is_array($pacotes) || $pacotes === []) {
        falhar('BATEDOR_PACOTES vazio ou inválido', 2);
    }
    $rxNome = '~' . (string) campo('lab.pacotes.nome', '^$') . '~';
    $rxVersao = '~' . (string) campo('lab.pacotes.versao', '^$') . '~';
    $rxIntocavel = '~' . (string) campo('lab.pacotes.intocaveis', '^$') . '~';
    $max = (int) campo('lab.pacotes.max', 0);
    if (count($pacotes) > $max) {
        falhar("mais de $max pacotes", 2);
    }
    $ja = instalados(DIR_APP, $versao);
    foreach ($pacotes as $n => $v) {
        if (!is_string($n) || !is_string($v) || !preg_match($rxNome, $n) || !preg_match($rxVersao, $v)
            || preg_match($rxIntocavel, $n) || isset($ja[$n])) {
            falhar("pacote recusado: $n", 2);
        }
    }
    $comp = ['name' => 'batedor/lab-sob-medida', 'require' => $pacotes, 'provide' => $ja,
        'config' => ['allow-plugins' => false, 'sort-packages' => true]];
    gravar($saida . '/composer.json', json_encode($comp, FLAGS_JSON | JSON_PRETTY_PRINT));
    [$c, $s] = rodar(['composer', 'install', '--no-progress', '--no-scripts', '--no-plugins',
        '--ignore-platform-req=ext-*'], $saida, env_composer(), $tempo);
    apagar_arvore('/tmp/composer');
    if ($c !== 0) {
        responder(['estado' => 'falhou', 'onde' => 'composer install dos pacotes pedidos', 'saida' => fim_texto($s, 900)], 1);
    }
    responder(['estado' => 'pronto', 'pacotes' => $pacotes, 'lock' => is_file($saida . '/composer.lock')]);
}

$alvo = dir_alvo();
if (!is_file($alvo . '/composer.json')) {
    falhar('o código da tag não tem composer.json');
}
$app = $saida . '/app';
apagar_arvore($app);
$n = copiar_arvore($alvo, $app);

[$c, $s] = rodar(['composer', 'install', '--no-progress', '--no-scripts', '--no-plugins', '--no-dev',
    '--ignore-platform-req=ext-*', '--prefer-dist'], $app, env_composer(['COMPOSER_ROOT_VERSION' => $versao]), $tempo);
apagar_arvore('/tmp/composer');
if ($c !== 0) {
    responder(['estado' => 'falhou', 'onde' => 'composer install', 'saida' => fim_texto($s, 900)], 1);
}
[$ok, $conferido] = conferir_autoload($app);
if (!$ok) {
    responder(['estado' => 'falhou', 'onde' => 'autoload no PHP da imagem', 'saida' => $conferido,
        'o_que_significa' => 'o vendor instalado não roda neste PHP; o PoC morreria antes de exercitar qualquer coisa'], 1);
}
$inst = instalados($app, $versao);
gravar($saida . '/instalados.json', json_encode($inst, FLAGS_JSON | JSON_PRETTY_PRINT));
responder(['estado' => 'pronto', 'tag' => getenv('BATEDOR_TAG') ?: '', 'versao' => $versao,
    'runtime' => PHP_VERSION, 'autoload' => $conferido, 'arquivos_da_tag' => $n, 'pacotes' => count($inst)]);
