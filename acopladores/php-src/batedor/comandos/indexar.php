<?php
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/c.php';
$inicio = microtime(true);
$resumo = indexar_c(dir_alvo(), dir_saida());
responder($resumo + ['segundos' => round(microtime(true) - $inicio, 2), 'indexador' => 'c.php (texto, sem pré-processar)']);
