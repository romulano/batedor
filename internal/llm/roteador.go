package llm

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"
)

// Chamador faz UMA pergunta a um modelo específico (com repetição, cache e diário por dentro).
type Chamador interface {
	Chamar(ctx context.Context, casa, papel string, p Pedido) (*Resposta, error)
}

// Tentativa é um item da ordem de tentativas.
type Tentativa struct {
	Casa      string
	Modelo    string
	Separacao string // "" | outra_casa | mesma_casa | mesmo_modelo
}

// Evento do roteador, para o laudo e a tela de chamadas.
type Evento struct {
	Quando  time.Time `json:"quando"`
	Tipo    string    `json:"tipo"`
	Papel   string    `json:"papel"`
	Casa    string    `json:"casa"`
	Modelo  string    `json:"modelo"`
	Detalhe string    `json:"detalhe"`
}

type bloqueio struct {
	ate    time.Time
	motivo string
}

// Roteador aplica as regras 1.1–1.7 do dono.
type Roteador struct {
	pol   Politica
	nomes []string
	fixos map[string][]Alvo
	ch    Chamador
	rel   Relogio

	mu        sync.Mutex
	rnd       *rand.Rand
	rr        int
	bloqueios map[string]bloqueio
	fora      map[Alvo]time.Time

	dormindo    int
	inicioSono  time.Time
	esperaTotal time.Duration

	contagem map[string]int
	eventos  []Evento
}

// NovoRoteador valida a política e prepara o estado compartilhado entre chamadas.
func NovoRoteador(pol Politica, ch Chamador, rel Relogio) (*Roteador, error) {
	if err := pol.Validar(); err != nil {
		return nil, err
	}
	if rel == nil {
		rel = RelogioReal{}
	}
	r := &Roteador{
		pol:       pol,
		ch:        ch,
		rel:       rel,
		fixos:     map[string][]Alvo{},
		bloqueios: map[string]bloqueio{},
		fora:      map[Alvo]time.Time{},
		contagem:  map[string]int{},
	}
	semente := pol.Semente
	if semente == 0 {
		semente = time.Now().UnixNano()
	}
	r.rnd = rand.New(rand.NewSource(semente))
	for _, c := range pol.Casas {
		r.nomes = append(r.nomes, c.Nome)
	}
	for papel, cfg := range pol.Papeis {
		for _, f := range cfg.Fixos {
			a, _ := pol.resolverFixo(f)
			r.fixos[papel] = append(r.fixos[papel], a)
		}
	}
	return r, nil
}

// Politica em uso.
func (r *Roteador) Politica() Politica { return r.pol }

func (r *Roteador) modelosDe(casa, nivel string) []string {
	c := r.pol.casa(casa)
	if c == nil {
		return nil
	}
	pesos, ok := reserva[nivel]
	if !ok {
		pesos = []string{nivel}
	}
	var saida []string
	visto := map[string]bool{}
	for _, n := range pesos {
		if m, ok := c.Modelos[n]; ok && !visto[m] {
			saida = append(saida, m)
			visto[m] = true
		}
	}
	return saida
}

func (r *Roteador) primeira() string {
	if r.pol.casa(r.pol.Modo) != nil {
		return r.pol.Modo
	}
	if r.pol.Modo == "alternado" {
		n := r.nomes[r.rr%len(r.nomes)]
		r.rr++
		return n
	}
	return r.nomes[r.rnd.Intn(len(r.nomes))]
}

func (r *Roteador) ordemAuto(nivel string, evitar *Alvo) []Tentativa {
	if evitar != nil && r.pol.casa(evitar.Casa) != nil {
		var outras []string
		for _, c := range r.nomes {
			if c != evitar.Casa {
				outras = append(outras, c)
			}
		}
		if r.pol.Modo == "sorteio" {
			r.rnd.Shuffle(len(outras), func(i, j int) { outras[i], outras[j] = outras[j], outras[i] })
		}
		var saida []Tentativa
		for _, c := range outras {
			for _, m := range r.modelosDe(c, nivel) {
				saida = append(saida, Tentativa{c, m, "outra_casa"})
			}
		}
		var mesmas []string
		for _, m := range r.modelosDe(evitar.Casa, nivel) {
			if m != evitar.Modelo {
				mesmas = append(mesmas, m)
			}
		}
		if len(mesmas) == 0 {
			// o nível só tem o modelo do autor: vale outro peso da casa, menos simples
			c := r.pol.casa(evitar.Casa)
			for _, n := range niveis {
				if m, ok := c.Modelos[n]; ok && m != evitar.Modelo && n != NivelSimples && !contem(mesmas, m) {
					mesmas = append(mesmas, m)
				}
			}
		}
		for _, m := range mesmas {
			saida = append(saida, Tentativa{evitar.Casa, m, "mesma_casa"})
		}
		if r.pol.MesmoModelo && evitar.Modelo != "" {
			saida = append(saida, Tentativa{evitar.Casa, evitar.Modelo, "mesmo_modelo"})
		}
		return saida
	}
	p := r.primeira()
	casas := []string{p}
	for _, c := range r.nomes {
		if c != p {
			casas = append(casas, c)
		}
	}
	porCasa := map[string][]string{}
	maior := 0
	for _, c := range casas {
		porCasa[c] = r.modelosDe(c, nivel)
		if len(porCasa[c]) > maior {
			maior = len(porCasa[c])
		}
	}
	// intercala: 1º modelo de cada casa, depois o 2º — recusa de um forte tenta a OUTRA casa
	// antes de outro peso da mesma casa
	var saida []Tentativa
	for i := 0; i < maior; i++ {
		for _, c := range casas {
			if i < len(porCasa[c]) {
				saida = append(saida, Tentativa{c, porCasa[c][i], ""})
			}
		}
	}
	return saida
}

func contem(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Ordem de tentativas de um papel. Exportada para os testes e para a tela de modelos.
func (r *Roteador) Ordem(papel string, evitar *Alvo) []Tentativa {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ordem(papel, evitar)
}

func (r *Roteador) ordem(papel string, evitar *Alvo) []Tentativa {
	cfg := r.pol.Papeis[papel]
	saida := r.ordemAuto(cfg.Nivel, evitar)
	if pref := cfg.CasaPreferida; pref != "" && r.pol.casa(pref) != nil {
		var a, b []Tentativa
		for _, t := range saida {
			if t.Casa == pref {
				a = append(a, t)
			} else {
				b = append(b, t)
			}
		}
		saida = append(a, b...)
	}
	fixos := r.fixos[papel]
	if len(fixos) == 0 {
		return saida
	}
	var conf, fim []Tentativa
	for _, f := range fixos {
		autor := evitar != nil && f == *evitar
		if autor && !r.pol.MesmoModelo {
			continue // 1.1 vence a configuração
		}
		sep := ""
		switch {
		case autor:
			sep = "mesmo_modelo"
		case evitar != nil && r.pol.casa(evitar.Casa) != nil:
			if f.Casa != evitar.Casa {
				sep = "outra_casa"
			} else {
				sep = "mesma_casa"
			}
		}
		t := Tentativa{f.Casa, f.Modelo, sep}
		if autor {
			fim = append(fim, t)
		} else {
			conf = append(conf, t)
		}
	}
	conf = append(conf, fim...)
	if len(conf) > 0 && !r.pol.ReservaAutomatica {
		return conf
	}
	ja := map[Alvo]bool{}
	for _, t := range conf {
		ja[Alvo{t.Casa, t.Modelo}] = true
	}
	for _, t := range saida {
		if !ja[Alvo{t.Casa, t.Modelo}] {
			conf = append(conf, t)
		}
	}
	return conf
}

func (r *Roteador) registrar(tipo, papel, casa, modelo, detalhe string) {
	r.contagem[tipo]++
	if len(detalhe) > 240 {
		detalhe = detalhe[:240]
	}
	r.eventos = append(r.eventos, Evento{r.rel.Agora().UTC(), tipo, papel, casa, modelo, detalhe})
	if len(r.eventos) > 300 {
		r.eventos = r.eventos[len(r.eventos)-300:]
	}
}

func (r *Roteador) bloqueada(casa string) bool {
	b, ok := r.bloqueios[casa]
	return ok && b.ate.After(r.rel.Agora())
}

func (r *Roteador) bloquear(casa string, esperar time.Duration, motivo string) {
	teto := time.Duration(r.pol.EsperaS) * time.Second
	s := teto
	if esperar > 0 && esperar < teto {
		s = esperar
	}
	if s < time.Minute {
		s = time.Minute
	}
	ate := r.rel.Agora().Add(s)
	if b, ok := r.bloqueios[casa]; !ok || b.ate.Before(ate) {
		if len(motivo) > 200 {
			motivo = motivo[:200]
		}
		r.bloqueios[casa] = bloqueio{ate, motivo}
	}
}

// Chat roteia a pergunta de um papel. evitar = autoria (nunca vai ao corpo, cache ou prompt).
func (r *Roteador) Chat(ctx context.Context, papel string, msgs []Mensagem, evitar *Alvo) (*Resposta, error) {
	cfg, ok := r.pol.Papeis[papel]
	if !ok {
		return nil, novoErro(Fatal, "papel %q não está na política", papel)
	}
	recusados := map[Alvo]bool{}
	var rota []Falha
	for rodada := 0; rodada <= r.pol.MaxEsperas; rodada++ {
		houveLimite := false
		r.mu.Lock()
		ordem := r.ordem(papel, evitar)
		r.mu.Unlock()
		for _, t := range ordem {
			alvo := Alvo{t.Casa, t.Modelo}
			r.mu.Lock()
			pular := recusados[alvo] || r.fora[alvo].After(r.rel.Agora())
			bloq := !pular && r.bloqueada(t.Casa)
			r.mu.Unlock()
			if pular {
				continue
			}
			if bloq {
				houveLimite = true
				continue
			}
			p := Pedido{Modelo: t.Modelo, Mensagens: msgs, MaxTokens: cfg.MaxTokens, Esforco: cfg.Esforco, JobSeconds: cfg.JobSeconds}
			resp, err := r.ch.Chamar(ctx, t.Casa, papel, p)
			if err == nil {
				resp.Casa, resp.ModeloPedido, resp.Separacao = t.Casa, t.Modelo, t.Separacao
				resp.Rota = append([]Falha(nil), rota...)
				r.mu.Lock()
				r.registrar("ok", papel, t.Casa, t.Modelo, "")
				if len(rota) > 0 {
					r.registrar("troca", papel, t.Casa, t.Modelo, fmt.Sprintf("%d falha(s) antes", len(rota)))
				}
				r.mu.Unlock()
				return resp, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var e *Erro
			if !errors.As(err, &e) {
				e = &Erro{Classe: Fatal, Msg: err.Error()}
			}
			detalhe := e.Msg
			if len(detalhe) > 200 {
				detalhe = detalhe[:200]
			}
			f := Falha{Casa: t.Casa, Modelo: t.Modelo, Detalhe: detalhe}
			r.mu.Lock()
			switch e.Classe {
			case Limite: // 1.4: a casa fica bloqueada e a MESMA pergunta segue
				houveLimite = true
				r.bloquear(t.Casa, e.Esperar, e.Msg)
				f.Falha = "limite"
			case Recusa: // 1.6
				recusados[alvo] = true
				f.Falha = "recusa"
			case ModeloIndisponivel:
				recusados[alvo] = true
				r.fora[alvo] = r.rel.Agora().Add(time.Duration(r.pol.EsperaS) * time.Second)
				f.Falha = "modelo_indisponivel"
			default: // desistiu depois das repetições: não bloqueia, não marca
				f.Falha = "erro"
			}
			r.registrar(f.Falha, papel, t.Casa, t.Modelo, e.Msg)
			r.mu.Unlock()
			rota = append(rota, f)
		}
		if !houveLimite {
			break
		}
		if rodada == r.pol.MaxEsperas {
			return nil, &Erro{Classe: Limite, Msg: fmt.Sprintf("papel %s: todas as casas seguiram sem cota depois de %d esperas", papel, r.pol.MaxEsperas)}
		}
		if err := r.dormirAteLiberar(ctx, papel); err != nil {
			return nil, err
		}
	}
	if len(rota) > 0 {
		todas := true
		for _, f := range rota {
			if f.Falha != "recusa" && f.Falha != "modelo_indisponivel" {
				todas = false
			}
		}
		if todas {
			return nil, &Erro{Classe: Recusa, Msg: fmt.Sprintf("todos os modelos recusaram o papel %s: %s", papel, resumoRota(rota))}
		}
		return nil, &Erro{Classe: Fatal, Msg: fmt.Sprintf("nenhum modelo respondeu o papel %s: %s", papel, resumoRota(rota))}
	}
	return nil, &Erro{Classe: Fatal, Msg: fmt.Sprintf("nenhum modelo respondeu o papel %s (lista vazia)", papel)}
}

func resumoRota(rota []Falha) string {
	var p []string
	for _, f := range rota {
		p = append(p, f.Casa+"/"+f.Modelo+":"+f.Falha)
	}
	return strings.Join(p, ", ")
}

// dormirAteLiberar (regra 1.5): dorme até a primeira casa liberar, entre 60 s e espera_s.
// O tempo dormido é medido como união de intervalos (várias chamadas dormindo contam uma vez)
// e estende o relógio da caça.
func (r *Roteador) dormirAteLiberar(ctx context.Context, papel string) error {
	r.mu.Lock()
	agora := r.rel.Agora()
	teto := time.Duration(r.pol.EsperaS) * time.Second
	s := teto
	var primeiro time.Time
	for _, b := range r.bloqueios {
		if b.ate.After(agora) && (primeiro.IsZero() || b.ate.Before(primeiro)) {
			primeiro = b.ate
		}
	}
	if !primeiro.IsZero() {
		s = primeiro.Sub(agora)
	}
	if s > teto {
		s = teto
	}
	if s < time.Minute {
		s = time.Minute
	}
	if r.dormindo == 0 {
		r.inicioSono = agora
	}
	r.dormindo++
	r.registrar("espera", papel, "", "", fmt.Sprintf("%.0fs", s.Seconds()))
	r.mu.Unlock()

	err := r.rel.Dormir(ctx, s)

	r.mu.Lock()
	r.dormindo--
	if r.dormindo == 0 {
		r.esperaTotal += r.rel.Agora().Sub(r.inicioSono)
	}
	r.mu.Unlock()
	return err
}

// TempoEmEspera é o tempo de parede com ao menos uma pergunta dormindo por limite.
func (r *Roteador) TempoEmEspera() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.esperaTotal
	if r.dormindo > 0 {
		t += r.rel.Agora().Sub(r.inicioSono)
	}
	return t
}

// Estado resumido para o laudo e o site.
type EstadoRoteador struct {
	Contagem  map[string]int       `json:"contagem"`
	Bloqueios map[string]time.Time `json:"bloqueios"`
	Fora      []string             `json:"fora"`
	EsperaS   float64              `json:"espera_s"`
	Eventos   []Evento             `json:"eventos"`
}

// Estado copia o estado atual.
func (r *Roteador) Estado() EstadoRoteador {
	espera := r.TempoEmEspera()
	r.mu.Lock()
	defer r.mu.Unlock()
	e := EstadoRoteador{Contagem: map[string]int{}, Bloqueios: map[string]time.Time{}, EsperaS: espera.Seconds()}
	for k, v := range r.contagem {
		e.Contagem[k] = v
	}
	agora := r.rel.Agora()
	for c, b := range r.bloqueios {
		if b.ate.After(agora) {
			e.Bloqueios[c] = b.ate.UTC()
		}
	}
	for a, ate := range r.fora {
		if ate.After(agora) {
			e.Fora = append(e.Fora, a.Casa+"/"+a.Modelo)
		}
	}
	e.Eventos = append([]Evento(nil), r.eventos...)
	return e
}
