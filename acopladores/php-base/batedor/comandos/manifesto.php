<?php
declare(strict_types=1);
// Devolve o manifesto da imagem, como está: os BYTES do arquivo, depois de conferir que é JSON.
// Decodificar e recodificar em PHP trocaria `{}` por `[]` (array vazio não distingue objeto de
// lista) e o Batedor recusaria um campo que é mapa. Quem valida é o Batedor.
manifesto();
$bruto = (string) file_get_contents(raiz_acoplador() . '/manifesto.json');
echo rtrim($bruto), "\n";
