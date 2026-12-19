# Blocos de prompt (F5)

Cada bloco é um arquivo de texto com o vocabulário da linguagem/framework para uma etapa do ciclo
de caça: `hipotese.md`, `revisor.md`, `comprovador.md`, `refutador.md`, `regua.md`,
`reprodutor.md`. O manifesto aponta para eles no campo `prompts` (`{"hipotese": "prompts/hipotese.md"}`).
O Batedor monta o prompt final (regras, nonce, formato de resposta); o bloco só traz o que é
específico do alvo: onde ficam as fronteiras, quais sinks importam, o que o fornecedor considera
uso documentado.
