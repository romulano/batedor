<?php
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/esqueleto.php';
require_once raiz_acoplador() . '/lib/indice.php';
$inicio = microtime(true);
$resumo = indexar(dir_alvo(), dir_saida());
responder($resumo + ['segundos' => round(microtime(true) - $inicio, 2),
    'php' => PHP_VERSION, 'parser' => \Composer\InstalledVersions::getPrettyVersion('nikic/php-parser')]);
