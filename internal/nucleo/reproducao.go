package nucleo

// Estados da etapa 9 (roteiro de reprodução conferido por execução com nonce novo).
const (
	Conferido    = "CONFERIDO"
	Parcial      = "PARCIAL"
	NaoConferido = "NAO_CONFERIDO"
	SemLab       = "SEM_LAB"
)

// EstadosReproducao na ordem de exibição.
var EstadosReproducao = []string{Conferido, Parcial, NaoConferido, SemLab, Indisponivel}

// EstadoReproducao confere o roteiro. Diferente do ciclo: aqui o nonce TEM de aparecer, e erro
// de harness depois do controle positivo sem efeito dá PARCIAL (não INVALIDO).
func EstadoReproducao(estadoExec string, m Marcadores) (string, string) {
	switch {
	case estadoExec == ExecSemLab:
		return SemLab, "o lab da versão não está preparado ou o lab sob medida não montou"
	case estadoExec != ExecRodou:
		return NaoConferido, "o roteiro não rodou no lab (estado " + estadoExec + ")"
	case !m.TemNonce:
		return NaoConferido, "a saída não trouxe o nonce desta conferência: não é prova, é resíduo"
	case m.ErroHarness != "" && !m.ControlePositivoOK:
		return NaoConferido, "parou antes de exercitar o ponto: " + m.ErroHarness
	case !m.ControlePositivoOK:
		return NaoConferido, "o controle positivo não disparou: o roteiro não exercitou o ponto"
	case !m.Disparou:
		return Parcial, "o roteiro exercitou o ponto, mas o efeito não apareceu nesta execução"
	}
	return Conferido, "o roteiro reproduziu o efeito com o nonce desta conferência"
}

// ProntoParaHumano = CVE_CANDIDATA na etapa 8 E CONFERIDO na etapa 9. A etapa 9 nunca muda
// o rótulo da etapa 8.
func ProntoParaHumano(rotuloEtapa8, estadoEtapa9 string) bool {
	return rotuloEtapa8 == CVECandidata && estadoEtapa9 == Conferido
}
