<?php
// TRIVIAL: não faz nada de perigoso. A prova de estabilidade roda este PoC centenas de vezes no
// PHP asan da tag: nenhuma execução pode cair nem acusar sanitizer.
echo "EXECUCAO_NONCE: __NONCE__\n";
$x = str_repeat('a', 10) . json_encode(['b' => [1, 2.5, null, "ç"]]) . implode(',', array_map('strrev', ['ab', 'cd']));
if ($x === 'aaaaaaaaaa{"b":[1,2.5,null,"\u00e7"]}ba,dc') {
    echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
}
