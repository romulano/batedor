<?php
// Roteador do servidor HTTP do controle sob medida: devolve o pid do worker que atendeu.
if (($_SERVER['REQUEST_URI'] ?? '') === '/pid') {
    usleep(200000);
    echo getmypid();
    return true;
}
http_response_code(404);
echo "nada aqui";
