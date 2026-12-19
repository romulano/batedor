package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"batedor/internal/caca"
	"batedor/internal/fonte"
)

// Pedidos de job vindos do site. Cada tipo tem uma estrutura própria: campo desconhecido é
// recusado, cada valor é conferido aqui e o que vai para a fila é a estrutura re-serializada (não
// o corpo que o navegador mandou). O worker valida de novo do lado dele.

var (
	rxImagem = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,200}$`)
	rxVersao = regexp.MustCompile(`^\d{1,4}(\.\d{1,4}){0,2}$`)
)

type pedidoVazio struct{}

type pedidoAcopladorAdicionar struct {
	Imagem string `json:"imagem"`
}

type pedidoAcopladorTestar struct {
	ID int64 `json:"id"`
}

type pedidoMapa struct {
	Acoplador string `json:"acoplador"`
	Tag       string `json:"tag,omitempty"`
	Atualizar bool   `json:"atualizar,omitempty"`
	Baixar    bool   `json:"baixar_advisories,omitempty"`
	SemCadeia bool   `json:"sem_cadeias,omitempty"`
}

type pedidoLab struct {
	Acoplador    string `json:"acoplador"`
	Tag          string `json:"tag"`
	Refazer      bool   `json:"refazer,omitempty"`
	SemSobMedida bool   `json:"sem_sob_medida,omitempty"`
	Servicos     bool   `json:"servicos,omitempty"`
}

// pedidoRodada: o mesmo formato que a CLI enfileira (caca.Params + as opções do worker).
type pedidoRodada struct {
	caca.Params
	Duble     bool `json:"duble,omitempty"`
	Atualizar bool `json:"atualizar,omitempty"`
}

type pedidoComprovar struct {
	Rodada        int64 `json:"rodada"`
	SemRede       bool  `json:"sem_rede,omitempty"`
	SemReproducao bool  `json:"sem_reproducao,omitempty"`
	Refazer       bool  `json:"refazer,omitempty"`
}

func validarNomeAcoplador(n string) error {
	if !rxNomeAcop.MatchString(n) {
		return fmt.Errorf("acoplador inválido")
	}
	return nil
}

func validarTag(t string) error {
	if t == "" || len(t) > 100 {
		return fmt.Errorf("tag inválida")
	}
	return fonte.ValidarRef(t)
}

// lerPedido decodifica estrito (sem campo desconhecido, um objeto só) e valida por tipo.
func lerPedido(tipo string, corpo json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(corpo)) == 0 || string(bytes.TrimSpace(corpo)) == "null" {
		corpo = json.RawMessage("{}")
	}
	estrito := func(v any) error {
		d := json.NewDecoder(bytes.NewReader(corpo))
		d.DisallowUnknownFields()
		if err := d.Decode(v); err != nil {
			return fmt.Errorf("parâmetros: %v", err)
		}
		if d.More() {
			return fmt.Errorf("parâmetros: lixo depois do objeto")
		}
		return nil
	}
	switch tipo {
	case "diagnostico", "sondar_alfred":
		var p pedidoVazio
		return p, estrito(&p)
	case "acoplador_adicionar":
		var p pedidoAcopladorAdicionar
		if err := estrito(&p); err != nil {
			return nil, err
		}
		p.Imagem = strings.TrimSpace(p.Imagem)
		if !rxImagem.MatchString(p.Imagem) || strings.Contains(p.Imagem, "..") {
			return nil, fmt.Errorf("imagem inválida (ex.: batedor-acoplador-laravel:1)")
		}
		return p, nil
	case "acoplador_testar":
		var p pedidoAcopladorTestar
		if err := estrito(&p); err != nil {
			return nil, err
		}
		if p.ID <= 0 {
			return nil, fmt.Errorf("id inválido")
		}
		return p, nil
	case "mapa", "mapa_retro_todas":
		var p pedidoMapa
		if err := estrito(&p); err != nil {
			return nil, err
		}
		if err := validarNomeAcoplador(p.Acoplador); err != nil {
			return nil, err
		}
		if tipo == "mapa" {
			if err := validarTag(p.Tag); err != nil {
				return nil, err
			}
		} else if p.Tag != "" {
			return nil, fmt.Errorf("o retro de todas as tags não leva tag")
		}
		return p, nil
	case "lab_preparar", "lab_controle":
		var p pedidoLab
		if err := estrito(&p); err != nil {
			return nil, err
		}
		if err := validarNomeAcoplador(p.Acoplador); err != nil {
			return nil, err
		}
		if err := validarTag(p.Tag); err != nil {
			return nil, err
		}
		return p, nil
	case "rodada", "rodada_ensaio":
		var p pedidoRodada
		if err := estrito(&p); err != nil {
			return nil, err
		}
		if err := validarNomeAcoplador(p.Acoplador); err != nil {
			return nil, err
		}
		p.Versao = strings.TrimPrefix(strings.TrimSpace(p.Versao), "v")
		if p.Versao != "" && !rxVersao.MatchString(p.Versao) {
			return nil, fmt.Errorf("versão inválida: use o major (13) ou a tag exata (13.37.0)")
		}
		if p.Versao != "" && p.DesdeAMaisAntiga {
			return nil, fmt.Errorf("escolha uma versão OU desde a mais antiga")
		}
		if err := p.Params.Validar(); err != nil {
			return nil, err
		}
		return p, nil
	case "rodada_comprovar":
		var p pedidoComprovar
		if err := estrito(&p); err != nil {
			return nil, err
		}
		if p.Rodada <= 0 {
			return nil, fmt.Errorf("rodada inválida")
		}
		return p, nil
	}
	return nil, fmt.Errorf("tipo de job não permitido")
}
