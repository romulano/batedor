<?php
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/alcance.php';
$r = alcance(dir_alvo());
gravar(dir_saida() . '/alcance.json', json_encode($r, FLAGS_JSON));
responder(['marcas' => count($r['marcas']), 'fontes_lidas' => $r['fontes_lidas']]);
