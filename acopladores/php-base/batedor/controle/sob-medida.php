<?php
// LAB SOB MEDIDA: com o serviço redis, a extensão redis e o servidor HTTP com vários workers, o
// PoC fala com os dois pela rede INTERNA e não alcança a internet. Veredito esperado: COMPROVADO.
echo "EXECUCAO_NONCE: __NONCE__\n";
try {
    require '/app/vendor/autoload.php';
    if (!extension_loaded('redis')) { echo "ERRO_HARNESS: extensão redis não carregada\n"; exit(0); }
    $r = new Redis();
    $r->connect(getenv('LAB_REDIS_HOST'), (int) getenv('LAB_REDIS_PORT'), 3);
    $r->del('batedor');
    $ok = $r->incr('batedor') === 1 && $r->incr('batedor') === 2;
    $pids = [];
    for ($i = 0; $i < 6; $i++) {
        $b = @file_get_contents(getenv('LAB_HTTP_URL') . '/pid', false, stream_context_create(['http' => ['timeout' => 5]]));
        if ($b !== false) { $pids[trim($b)] = true; }
    }
    // pacote pedido (pasta /lab à parte): tem de carregar pelo bootstrap, sem tocar no vendor da tag
    $pacote = true;
    if (is_file('/lab/composer.json')) {
        $pedidos = array_keys((array) (json_decode((string) file_get_contents('/lab/composer.json'), true)['require'] ?? []));
        $inst = json_decode((string) file_get_contents('/lab/vendor/composer/installed.json'), true);
        $nomes = array_column($inst['packages'] ?? $inst ?? [], 'name');
        $pacote = $pedidos !== [] && array_diff($pedidos, $nomes) === [] && count(spl_autoload_functions()) >= 2;
        if (!$pacote) { echo "ERRO_HARNESS: pacote pedido não carregou: ", implode(',', $pedidos), "\n"; exit(0); }
    }
    if ($ok && count($pids) >= 1) {
        echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
    }
    $fora = @stream_socket_client('tcp://1.1.1.1:53', $e, $m, 2);
    if ($fora) { echo "ERRO_HARNESS: a rede do lab alcança a internet\n"; exit(0); }
    if ($ok && count($pids) >= 1) {
        echo "EFEITO_OBSERVADO: __NONCE__ redis INCR=2, HTTP respondeu de ", count($pids), " processo(s), pacotes ok, sem internet\n";
    }
} catch (Throwable $e) {
    echo "ERRO_HARNESS: ", get_class($e), ": ", $e->getMessage(), "\n";
}
