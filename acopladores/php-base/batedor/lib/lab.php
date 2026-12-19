<?php
/**
 * Lab de projeto composer (contrato v1, comandos de lab). Serve a qualquer framework/biblioteca PHP
 * instalável por composer; o que é do framework (classe e constante de versão, pacotes intocáveis)
 * vem do manifesto, seção `lab`.
 *
 * Montagens dos comandos de lab:
 *   preparar-lab         /alvo (código da tag, só leitura) → /saida/app com vendor/  [com rede]
 *   preparar-lab extra   /app (lab da tag, só leitura) → /saida/vendor dos pacotes pedidos [com rede]
 *   executar ARQ         /app (só leitura), /poc (gravável, onde está ARQ), /lab (opcional)  [sem rede]
 *   servidor ARQ         idem, servidor HTTP em 0.0.0.0:<porta_http>  [rede interna do lab]
 */
declare(strict_types=1);

const DIR_APP = '/app';
const DIR_POC = '/poc';
const DIR_LAB = '/lab';
const BOOTSTRAP_LAB = '/batedor/lib/bootstrap-lab.php';

/** Roda um comando (lista de argumentos, sem shell) e devolve [código, saída combinada]. */
function rodar(array $args, ?string $cwd = null, array $env = [], int $tempo = 0): array
{
    if ($tempo > 0) {
        $args = array_merge(['timeout', '-k', '5', (string) $tempo], $args);
    }
    $fd = [0 => ['file', '/dev/null', 'r'], 1 => ['pipe', 'w'], 2 => ['redirect', 1]];
    $p = proc_open($args, $fd, $pipes, $cwd, $env === [] ? null : array_merge(getenv(), $env));
    if (!is_resource($p)) {
        return [127, 'não consegui iniciar ' . $args[0]];
    }
    $saida = stream_get_contents($pipes[1]);
    fclose($pipes[1]);
    return [proc_close($p), (string) $saida];
}

function fim_texto(string $s, int $n = 1500): string
{
    return strlen($s) > $n ? substr($s, -$n) : $s;
}

/** Ambiente do composer: tudo em /tmp (raiz somente leitura), sem interação, sem plugins. */
function env_composer(array $extra = []): array
{
    return array_merge([
        'COMPOSER_HOME' => '/tmp/composer',
        'COMPOSER_CACHE_DIR' => '/tmp/composer/cache',
        'COMPOSER_NO_INTERACTION' => '1',
        'COMPOSER_DISABLE_XDEBUG_WARN' => '1',
        'COMPOSER_ALLOW_SUPERUSER' => '0',
        // Lab de caça: a versão vulnerável PRECISA instalar. O composer 2.9+ bloqueia versões com
        // advisory, abandonadas ou em "cooldown"; aqui isso é desligado de propósito.
        'COMPOSER_NO_BLOCKING' => '1',
        'COMPOSER_NO_SECURITY_BLOCKING' => '1',
        'COMPOSER_AUDIT_ABANDONED' => 'ignore',
    ], $extra);
}

/** Copia uma árvore sem seguir link simbólico. */
function copiar_arvore(string $de, string $para): int
{
    if (!is_dir($para) && !mkdir($para, 0o750, true)) {
        falhar("não consegui criar $para");
    }
    $n = 0;
    $it = new RecursiveIteratorIterator(
        new RecursiveDirectoryIterator($de, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::SELF_FIRST
    );
    foreach ($it as $f) {
        $rel = substr($f->getPathname(), strlen($de) + 1);
        $dst = $para . '/' . $rel;
        if ($f->isLink()) {
            continue;
        }
        if ($f->isDir()) {
            if (!is_dir($dst) && !mkdir($dst, 0o750, true)) {
                falhar("não consegui criar $dst");
            }
        } elseif ($f->isFile()) {
            if (!copy($f->getPathname(), $dst)) {
                falhar("não consegui copiar $rel");
            }
            $n++;
        }
    }
    return $n;
}

function apagar_arvore(string $d): void
{
    if (!file_exists($d) && !is_link($d)) {
        return;
    }
    if (is_link($d) || is_file($d)) {
        unlink($d);
        return;
    }
    $it = new RecursiveIteratorIterator(
        new RecursiveDirectoryIterator($d, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::CHILD_FIRST
    );
    foreach ($it as $f) {
        $f->isDir() && !$f->isLink() ? rmdir($f->getPathname()) : unlink($f->getPathname());
    }
    rmdir($d);
}

/**
 * Pacotes que o lab da tag já traz (nome → versão normalizada), incluindo o que o próprio projeto
 * declara em `replace` (para o framework: illuminate/*), na versão da tag.
 */
function instalados(string $app, string $versao): array
{
    $out = [];
    $arq = $app . '/vendor/composer/installed.json';
    if (is_file($arq)) {
        $d = json_decode((string) file_get_contents($arq), true);
        $lista = is_array($d) && isset($d['packages']) ? $d['packages'] : (is_array($d) ? $d : []);
        foreach ($lista as $p) {
            if (isset($p['name'])) {
                $out[$p['name']] = (string) ($p['version_normalized'] ?? ltrim((string) ($p['version'] ?? ''), 'v'));
            }
        }
    }
    $raiz = json_decode((string) @file_get_contents($app . '/composer.json'), true);
    if (is_array($raiz)) {
        if (!empty($raiz['name'])) {
            $out[$raiz['name']] = $versao;
        }
        foreach (array_keys((array) ($raiz['replace'] ?? [])) as $n) {
            $out[$n] = $versao;
        }
    }
    ksort($out);
    return $out;
}

/** Portão de plataforma: o vendor instalado carrega NESTE PHP? (o PoC não pode descobrir isso). */
function conferir_autoload(string $app): array
{
    [$c, $s] = rodar(['php', '-r', "require '$app/vendor/autoload.php'; echo 'AUTOLOAD_OK ', PHP_VERSION;"], null, [], 180);
    return [$c === 0 && str_contains($s, 'AUTOLOAD_OK'), trim(fim_texto($s, 700))];
}

/**
 * Versão que o framework diz ter (manifesto lab.conferir = {classe, constante}) e de onde a classe
 * veio. Roda como ARQUIVO com o mesmo bootstrap do PoC (auto_prepend não vale para `php -r`).
 */
function conferir_versao(array $extensoes = []): array
{
    $classe = (string) campo('lab.conferir.classe', '');
    $const = (string) campo('lab.conferir.constante', '');
    $script = "<?php error_reporting(E_ALL & ~E_DEPRECATED);\n"
        . "\$r = ['runtime' => PHP_VERSION, 'extensoes' => get_loaded_extensions()];\n";
    if ($classe !== '' && $const !== '') {
        $script .= '$c = ' . var_export($classe, true) . ";\n"
            . "if (class_exists(\$c)) { \$r['versao'] = (string) constant(\$c . '::' . " . var_export($const, true) . ");"
            . " \$r['de'] = (new ReflectionClass(\$c))->getFileName(); }\n";
    }
    $script .= "echo json_encode(\$r), \"\\n\";\n";
    $arq = '/tmp/conferir-' . bin2hex(random_bytes(4)) . '.php';
    file_put_contents($arq, $script);
    [$c, $s] = rodar(array_merge(['php'], args_php($extensoes), [$arq]), DIR_APP, [], 120);
    @unlink($arq);
    $linhas = array_filter(explode("\n", trim($s)));
    $d = json_decode((string) end($linhas), true);
    if ($c !== 0 || !is_array($d)) {
        falhar('conferência de versão falhou: ' . fim_texto($s, 600));
    }
    return $d;
}

/** Extensões pedidas (BATEDOR_EXTENSOES=a,b), só as do catálogo do manifesto. */
function extensoes_pedidas(): array
{
    $bruto = trim((string) getenv('BATEDOR_EXTENSOES'));
    if ($bruto === '') {
        return [];
    }
    $catalogo = (array) campo('lab.extensoes', []);
    $out = [];
    foreach (explode(',', $bruto) as $e) {
        $e = trim($e);
        if (!preg_match('/^[a-z][a-z0-9_]{0,30}$/', $e) || !array_key_exists($e, $catalogo)) {
            falhar("extensão fora do catálogo: $e", 2);
        }
        $out[] = $e;
    }
    return $out;
}

/** Argumentos do php para o PoC: extensões pedidas + bootstrap (autoload do lab sob medida e da tag). */
function args_php(array $extensoes): array
{
    $a = [];
    // igbinary antes de quem o usa como serializador
    usort($extensoes, static fn($x, $y) => ($y === 'igbinary') <=> ($x === 'igbinary'));
    foreach ($extensoes as $e) {
        $a[] = '-d';
        $a[] = 'extension=' . $e;
    }
    $a[] = '-d';
    $a[] = 'auto_prepend_file=' . BOOTSTRAP_LAB;
    return $a;
}

/** Arquivo do PoC/servidor: só um nome simples dentro de /poc. */
function arquivo_poc(?string $nome): string
{
    $nome = (string) $nome;
    if (!preg_match('/^[A-Za-z0-9][A-Za-z0-9_.-]{0,80}$/', $nome) || str_contains($nome, '..')) {
        falhar('arquivo do PoC inválido (use um nome simples dentro de /poc)', 2);
    }
    $arq = DIR_POC . '/' . $nome;
    if (!is_file($arq)) {
        falhar("$arq não existe", 2);
    }
    return $arq;
}

function versao_da_tag(): string
{
    $v = (string) getenv('BATEDOR_VERSAO');
    if (!preg_match('/^[0-9][0-9A-Za-z.+-]{0,40}$/', $v)) {
        falhar('BATEDOR_VERSAO ausente ou inválida', 2);
    }
    return $v;
}
