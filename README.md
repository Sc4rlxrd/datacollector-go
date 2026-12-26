# 💸 Datacollector Go — Coletor da Scarlxrd Watchlist

![Status](https://img.shields.io/badge/status-em%20desenvolvimento-yellow)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-modernc-003B57?logo=sqlite&logoColor=white)
![chromedp](https://img.shields.io/badge/Chrome-chromedp-4285F4?logo=googlechrome&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)

Coletor de preços em **Go** para a watchlist pessoal do projeto [Dashboard-Java-e-Python](https://github.com/Sc4rlxrd/Dashboard-Java-e-Python).

Ele lê uma lista de URLs, coleta nome e preço em cada loja, guarda o histórico em **SQLite** e exporta o histórico completo para um `precos.json`, o arquivo que o dashboard em **Python (Streamlit)** já sabe ler.

É a reescrita do collector em Java (Spring Boot + Selenium) com um objetivo claro: ficar mais leve, inclusive para rodar em VMs pequenas.

---

## 🎯 Objetivo e motivação

O collector em Java dependia de JVM, Spring, Selenium e ChromeDriver, e abria um navegador novo para cada URL. Em uma VM com cerca de 1 GB de RAM isso pesava demais.

Esta versão muda a abordagem:

| | Collector Java | Collector Go |
|---|---|---|
| Runtime | JVM + Spring Boot | Binário Go, sem CGO |
| Navegador | Selenium + ChromeDriver, um por URL | chromedp, um único Chrome por rodada |
| Quando usa navegador | Sempre | Só nas lojas que precisam, iniciado sob demanda |
| Sessão do site | Navegador novo por URL | Aba em contexto isolado por URL |
| Banco | H2 embutido (`.mv.db`) | SQLite em arquivo (`price-monitor.db`) |
| Lojas sem bloqueio | Selenium | HTTP puro, sem navegador |

---

## 🔄 Como uma rodada funciona

1. lê a watchlist em `urls.txt`, ignorando comentários, linhas em branco e URLs duplicadas;
2. valida cada URL (esquema http/https, host, sem usuário e senha, portas 80 e 443);
3. escolhe a loja pelo domínio;
4. baixa a página com o *fetcher* da loja, por HTTP ou pelo navegador;
5. extrai nome e preço;
6. classifica cada falha individualmente, sem interromper a rodada;
7. salva os produtos válidos no SQLite;
8. exporta o histórico completo para `precos.json` (arquivo temporário + rename atômico);
9. registra o resumo de sucessos e falhas e encerra.

O coletor é um processo **one-shot**: faz a rodada e termina. O dashboard lê somente o JSON gerado, sem acessar o banco.

---

## 🏗️ Arquitetura

```text
urls.txt
   │
   ▼
┌─────────────────────────────────┐
│ Runner                          │  rodada sequencial, espera entre URLs, resumo de falhas
└───────────────┬─────────────────┘
                ▼
┌─────────────────────────────────┐
│ Service                         │  valida a URL, escolhe a loja, aplica o timeout por URL
└───────────────┬─────────────────┘
                ▼
┌─────────────────────────────────┐
│ Scraper da loja (Strategy)      │  um arquivo por loja
└───────┬───────────────┬─────────┘
        ▼               ▼
  Fetcher HTTP    Fetcher de navegador ──► Chrome headless (Docker ou local)
        │               │
        └───────┬───────┘
                ▼
     SQLite (histórico) ──► precos.json ──► Dashboard (Streamlit)
```

Decisões principais:

- **Strategy por loja.** Cada loja implementa a interface `Scraper` (`Store`, `Supports`, `Scrape`) e é registrada em `cmd/collector/main.go`.
- **Fetcher separado do scraper.** O scraper só interpreta a página. Quem baixa é um `Fetcher`, que pode ser HTTP puro (leve) ou navegador (para sites renderizados por JavaScript ou protegidos). Trocar de um para o outro é uma linha no `main.go`.
- **Preço em centavos inteiros.** Nada de ponto flutuante; o JSON sai com duas casas decimais.
- **Erros tipados.** Toda falha vira um `CollectionError` com tipo, loja e URL.

---

## 🏪 Suporte às lojas

| Loja | Como coleta | Situação | Observação |
|---|---|---|---|
| KaBuM | HTTP | ✅ Funcional | Lê JSON-LD, `__NEXT_DATA__` ou o preço visível |
| Amazon | Navegador | ✅ Funcional | Por HTTP puro costuma cair na verificação de captcha |
| BoaDica | Navegador | ✅ Funcional | Página em Angular: o preço só existe depois de renderizada |
| TerabyteShop | Navegador | ✅ Funcional  | O Cloudflare pode exibir uma verificação; há nova tentativa em sessão limpa |
| OLX | Navegador | ✅ Funcional | Lê `__ADVIEW_STATE__`, com JSON-LD como alternativa; detecta anúncio indisponível |
| Mercado Livre | Navegador | ❌ Indisponível | Pode redirecionar para uma verificação de conta |

> Sites de comércio eletrônico mudam HTML, seletores e políticas de automação sem aviso. Os scrapers podem precisar de manutenção periódica.

---

## ❌ Classificação de falhas

```text
NETWORK_ERROR
TIMEOUT
PRODUCT_NOT_FOUND
PRODUCT_UNAVAILABLE
OUT_OF_STOCK
PRICE_NOT_FOUND
SELECTOR_CHANGED
ANTI_BOT_BLOCKED
RATE_LIMITED
INVALID_URL
UNKNOWN
```

Ao fim da rodada, o log traz um resumo como:

```text
coleta concluída parcialmente   sucessos=12 falhas=3
resumo das falhas da coleta     falhas=map[ANTI_BOT_BLOCKED:2 PRICE_NOT_FOUND:1]
```

Códigos de saída:

| Código | Significado |
|---|---|
| `0` | Pelo menos um produto foi coletado (falhas parciais ficam no resumo) |
| `1` | A rodada falhou: nenhum produto coletado, ou erro ao exportar |
| `2` | Erro de configuração ou de inicialização (variável inválida, banco, serviço) |

---

## 🧰 Requisitos

- Go 1.26 ou superior
- Docker e Docker Compose, para o Chrome headless (recomendado)
- ou um Chrome/Chromium local, apontado por `CHROME_BIN`

Só a KaBuM funciona sem navegador.

---

## 🚀 Executando localmente

### 1. Clonar

```bash
git clone https://github.com/Sc4rlxrd/datacollector-go.git
cd datacollector-go
```

### 2. Configurar a watchlist

Edite o `urls.txt`. Linhas vazias e linhas iniciadas por `#` são ignoradas:

```text
# KaBuM
https://www.kabum.com.br/produto/...

# Amazon
https://www.amazon.com.br/dp/...
```

Use a URL limpa da barra de endereço: sem `utm_*`, sem `#...` e **sem barras invertidas**. No Zsh, cole a URL entre aspas simples quando usar em comandos.

### 3. Subir o Chrome headless

```bash
docker compose up -d chrome
curl -s http://127.0.0.1:9222/json/version | head -5
```

O `compose.yaml` roda `chromedp/headless-shell` com a porta de debug publicada **somente em `127.0.0.1`**. Essa porta dá controle total do navegador: nunca a publique fora do loopback.

### 4. Rodar o coletor

```bash
CHROME_REMOTE_URL=ws://127.0.0.1:9222/ \
COLLECTOR_URLS_FILE=./urls.txt \
COLLECTOR_DB_PATH=./out/price-monitor.db \
COLLECTOR_OUTPUT_FILE=./out/precos.json \
COLLECTOR_DELAY_MS=8000 \
go run ./cmd/collector
```

### 5. Conferir o resultado

```bash
ls -lh out/price-monitor.db out/precos.json
jq 'length, (.[0] | keys)' out/precos.json
```

A cada rodada o JSON acumula o histórico, então o `length` cresce.

### 6. Encerrar

```bash
docker compose down
```

### Sem Docker

Aponte para um Chrome ou Chromium instalado no sistema:

```bash
CHROME_BIN=/usr/bin/google-chrome-stable go run ./cmd/collector
```

---

## ⚙️ Configuração

| Variável | Padrão | Descrição |
|---|---|---|
| `COLLECTOR_URLS_FILE` | `/app/urls.txt` | Arquivo da watchlist |
| `COLLECTOR_DB_PATH` | `/app/data/price-monitor.db` | Banco SQLite com o histórico |
| `COLLECTOR_OUTPUT_FILE` | `/app/data/precos.json` | JSON exportado para o dashboard |
| `COLLECTOR_DELAY_MS` | `8000` | Espera entre URLs, em milissegundos |
| `COLLECTOR_LOG_LEVEL` | `INFO` | `DEBUG`, `INFO`, `WARN` ou `ERROR` |
| `COLLECTOR_DEBUG_DIR` | vazio | Se definido, grava o HTML recebido de cada página (diagnóstico) |
| `CHROME_REMOTE_URL` | vazio | Chrome já em execução, como `ws://127.0.0.1:9222/` (também aceita `http://`) |
| `CHROME_BIN` | vazio | Binário local do Chrome; sem ele, o chromedp procura um no sistema |

O timeout por URL é de 90 s.

---

## 💾 Dados

### SQLite

O histórico fica em um único arquivo, `price-monitor.db`:

```sql
CREATE TABLE product (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  store           TEXT    NOT NULL,
  model           TEXT    NOT NULL,
  price_cents     INTEGER NOT NULL CHECK (price_cents > 0),
  collection_date TEXT    NOT NULL,  -- yyyy-MM-dd HH:mm:ss, horário de São Paulo
  url             TEXT    NOT NULL
);
```

O preço é guardado em centavos inteiros e o schema é versionado por `PRAGMA user_version`.

### precos.json

Gerado do banco ao fim de cada rodada, com o histórico completo:

```json
[
  {
    "id": 1,
    "store": "KaBuM",
    "model": "Notebook Gamer Predator Helios Neo 16 AI",
    "price": 10924.05,
    "collectionDate": "2026-12-19 14:48:46",
    "url": "https://www.kabum.com.br/produto/989341/..."
  }
]
```

A escrita é atômica (arquivo temporário e rename), então o dashboard nunca lê um arquivo pela metade. Os arquivos `*.db` e a pasta `out/` não vão para o Git.

---

## 📊 Dashboard

O dashboard continua no projeto [Dashboard-Java-e-Python](https://github.com/Sc4rlxrd/Dashboard-Java-e-Python) e não precisa de mudanças: ele lê o `precos.json` com `pd.read_json` e exige as colunas `collectionDate`, `model`, `price` e `store`. Basta disponibilizar o JSON gerado aqui no diretório de dados do dashboard.

---

## 🗂️ Estrutura do projeto

```text
.
├── cmd/
│   ├── collector/main.go      # entrypoint: configuração, fiação e código de saída
│   └── probe/main.go          # ferramenta de diagnóstico de páginas
├── internal/
│   ├── browser/               # Fetcher via chromedp (Chrome local ou remoto)
│   ├── collector/             # runner (rodada) e service (validação e roteamento)
│   ├── domain/                # Store, tipos de erro, CollectionError, Product
│   ├── price/                 # parser de preço (centavos inteiros)
│   ├── scraper/               # um arquivo por loja + fetch HTTP
│   └── storage/               # persistência em SQLite
├── compose.yaml               # Chrome headless para desenvolvimento
├── urls.txt                   # watchlist
├── go.mod
└── go.sum
```

---

## ➕ Adicionando uma loja

1. crie `internal/scraper/<loja>.go` implementando `Scraper` (`Store`, `Supports`, `Scrape`);
2. receba um `Fetcher` no construtor, HTTP ou navegador, conforme a loja;
3. devolva falhas com `domain.NewError(...)` e o tipo mais específico possível;
4. registre o scraper em `cmd/collector/main.go`;
5. escreva testes offline com `httptest` ou um *fetcher* falso, copiando a estrutura de uma página real;
6. teste a URL real antes de confiar nos seletores (veja a próxima seção).

---

## 🔎 Diagnóstico

### Ferramenta `probe`

Busca qualquer URL com o navegador e mostra o que chegou, sem precisar de scraper:

```bash
CHROME_REMOTE_URL=ws://127.0.0.1:9222/ COLLECTOR_DEBUG_DIR=./out/debug \
go run ./cmd/probe 'https://www.exemplo.com.br/produto/123'
```

A saída traz a URL final, o título, o tamanho da página e contagens de `R$`, blocos JSON-LD e `__NEXT_DATA__`. Um título como `Just a moment...` indica uma página de verificação.

### HTML recebido

Com `COLLECTOR_DEBUG_DIR` definido, o coletor grava em disco o HTML de cada página (inclusive as de bloqueio). É a forma mais rápida de entender por que um seletor falhou.

---

## 🧪 Testes

```bash
go vet ./...
go test ./... -race
```

Os testes não acessam a internet: usam `httptest` e fetchers falsos, com páginas que reproduzem a estrutura das lojas. Arquivos `*_real_test.go` usam páginas salvas localmente em `out/` e ficam fora do Git.

---

## ⚠️ Limitações

- alterações no HTML das lojas podem quebrar seletores;
- páginas podem exigir cookies, CAPTCHA ou verificação de tráfego;
- o bloqueio por HTTP puro é intermitente em algumas lojas, e por isso elas usam o navegador;
- o Cloudflare da TerabyteShop pode barrar sessões automatizadas de forma instável;
- a coleta por navegador foi validada em IP residencial; o comportamento em IP de datacenter ainda precisa ser testado;
- o projeto **não tenta contornar CAPTCHAs ou verificações**: quando uma loja bloqueia, a falha é classificada e registrada;
- preços dependem de usuário, região, estoque e forma de pagamento, e podem não refletir cupons, frete ou promoções condicionais.

---

## 🛣️ Roadmap

- [ ] Dockerfile do coletor
- [ ] Compose local com dashboard e coletor em Go
- [ ] Deploy na Oracle Cloud, subindo e derrubando o Chrome a cada rodada
- [ ] Fixar a imagem do Chrome por digest
- [ ] Importar o histórico antigo do collector em Java

---

## 👤 Autor

Desenvolvido por **Guilherme D. Santos — Scarlxrd**.

GitHub: <https://github.com/Sc4rlxrd>

---

## 📄 Observação

Projeto de uso pessoal e educacional. Use delays razoáveis entre as coletas e respeite os termos de uso das lojas.
