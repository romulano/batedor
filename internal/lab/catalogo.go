// Package lab monta e roda o lab de um acoplador: o lab padrão (só o runtime e o alvo da tag, sem
// rede) e o LAB SOB MEDIDA (serviços, extensões, pacotes e servidor HTTP pedidos pela hipótese,
// numa rede INTERNA, apagados no fim). O que é da linguagem fica no acoplador (comandos
// preparar-lab, executar, servidor); o que é genérico — catálogo de serviços, normalização do
// pedido, rede, limpeza — fica aqui.
package lab

import (
	"fmt"
	"sort"
	"strings"
)

// Servico do catálogo FECHADO: o pedido escolhe daqui e pode escolher a VERSÃO (dentro do padrão),
// mas nunca a imagem. Imagem arbitrária seria código arbitrário com rede na montagem.
//
// Todo serviço roda com as travas do proxy (raiz somente leitura, sem capabilities): por isso o
// usuário é o da própria imagem (o entrypoint não precisa trocar de usuário) e as pastas em que o
// serviço escreve são tmpfs — banco nasce vazio e morre com o lab.
type Servico struct {
	Imagem    string
	Tag       string
	Rx        string // padrão aceito para a tag pedida
	Porta     int
	Env       map[string]string
	PoC       map[string]string // credenciais que o PoC recebe em LAB_<SERVIÇO>_<CHAVE>
	Usuario   string
	Tmpfs     map[string]string
	Descricao string
}

var Catalogo = map[string]Servico{
	"redis": {Imagem: "redis", Tag: "7-alpine", Rx: `[5-8](\.[0-9]+){0,2}(-alpine)?`, Porta: 6379,
		Usuario: "999:1000", Tmpfs: map[string]string{"/data": "rw,nosuid,size=128m,mode=1777"},
		Descricao: "Redis (cache, sessão, fila, throttle, lock)"},
	"memcached": {Imagem: "memcached", Tag: "1.6-alpine", Rx: `1\.[0-9]+(\.[0-9]+)?(-alpine)?`, Porta: 11211,
		Descricao: "Memcached (cache)"},
	"mysql": {Imagem: "mysql", Tag: "8.4.7", Rx: `(5\.7|8\.[0-9]+|9\.[0-9]+)(\.[0-9]+)?`, Porta: 3306,
		Env: map[string]string{"MYSQL_ROOT_PASSWORD": "lab", "MYSQL_DATABASE": "lab"},
		PoC: map[string]string{"USER": "root", "PASSWORD": "lab", "DATABASE": "lab"}, Usuario: "999:999",
		Tmpfs:     map[string]string{"/var/lib/mysql": "rw,nosuid,size=1g,mode=1777", "/var/run/mysqld": "rw,nosuid,size=8m,mode=1777"},
		Descricao: "MySQL (banco VAZIO, descartável)"},
	"mariadb": {Imagem: "mariadb", Tag: "10.11", Rx: `1[01]\.[0-9]+(\.[0-9]+)?`, Porta: 3306,
		Env: map[string]string{"MARIADB_ROOT_PASSWORD": "lab", "MARIADB_DATABASE": "lab"},
		PoC: map[string]string{"USER": "root", "PASSWORD": "lab", "DATABASE": "lab"}, Usuario: "999:999",
		Tmpfs:     map[string]string{"/var/lib/mysql": "rw,nosuid,size=1g,mode=1777", "/run/mysqld": "rw,nosuid,size=8m,mode=1777"},
		Descricao: "MariaDB (banco VAZIO, descartável)"},
	"postgres": {Imagem: "postgres", Tag: "17-alpine", Rx: `1[2-9](\.[0-9]+)?(-alpine)?`, Porta: 5432,
		Env: map[string]string{"POSTGRES_PASSWORD": "lab", "POSTGRES_DB": "lab"},
		PoC: map[string]string{"USER": "postgres", "PASSWORD": "lab", "DATABASE": "lab"}, Usuario: "70:70",
		Tmpfs:     map[string]string{"/var/lib/postgresql/data": "rw,nosuid,size=1g,uid=70,gid=70,mode=0700", "/var/run/postgresql": "rw,nosuid,size=8m,uid=70,gid=70"},
		Descricao: "PostgreSQL (banco VAZIO, descartável)"},
	"mailpit": {Imagem: "axllent/mailpit", Tag: "v1.31.3", Rx: `v1\.[0-9]+\.[0-9]+`, Porta: 1025,
		Usuario:   "1000:1000",
		Descricao: "SMTP de teste na 1025, com API HTTP na 8025 (GET http://mailpit:8025/api/v1/messages)"},
}

// NomesDoCatalogo em ordem alfabética.
func NomesDoCatalogo() []string {
	var n []string
	for k := range Catalogo {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// ChavesPoC em ordem (para o ambiente e a descrição saírem sempre iguais).
func (s Servico) ChavesPoC() []string {
	var k []string
	for c := range s.PoC {
		k = append(k, c)
	}
	sort.Strings(k)
	return k
}

// ImagemCompleta: imagem:tag.
func (s Servico) ImagemCompleta(tag string) string { return s.Imagem + ":" + tag }

func nomeEnv(servico string) string { return strings.ToUpper(strings.ReplaceAll(servico, "-", "_")) }

// Validar confere que o catálogo é coerente (teste).
func validarCatalogo() error {
	for n, s := range Catalogo {
		if s.Imagem == "" || s.Tag == "" || s.Porta <= 0 {
			return fmt.Errorf("serviço %s incompleto", n)
		}
	}
	return nil
}
