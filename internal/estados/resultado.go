package estados

// Resultado de qualquer verificação ou portão. Regra do projeto: indisponível e não avaliado
// nunca são reprovado — ausência de evidência não é evidência negativa.
type Resultado string

const (
	Passou       Resultado = "passou"
	Reprovou     Resultado = "reprovou"
	Indisponivel Resultado = "indisponivel"
	NaoAvaliado  Resultado = "nao_avaliado"
)

func (r Resultado) Valido() bool {
	switch r {
	case Passou, Reprovou, Indisponivel, NaoAvaliado:
		return true
	}
	return false
}
