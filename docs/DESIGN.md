# Note di design (per chi viene da PHP)

Queste note spiegano il *perché* delle scelte fatte nel port, con qualche parallelo con PHP/Laravel dove aiuta.

## Struttura del modulo

Il motore sta nel package root (`github.com/Procionegobbo/polygen-go`, `package polygen`), la CLI in `cmd/polygen`. È la convenzione Go più diffusa per le librerie con un eseguibile allegato: chi importa la libreria non si porta dietro il `main`, e `go install .../cmd/polygen@latest` installa il comando.

Tutto il motore è in un solo package, con un'API pubblica piccola (`Parse`, `ParseFile`, `Grammar`, `Generator`, le `Option`, `Error`, `Warning`). AST, lexer, parser e preprocessore sono non esportati (minuscolo = privato al package, l'equivalente di `private`/`internal` ma a livello di package, non di classe). Così posso cambiare l'implementazione senza rompere chi usa la libreria. Avrei potuto separare `parser/`, `ast/` ecc. in sotto-package, ma in Go i package non sono namespace decorativi come in PHP: ogni confine di package obbliga a esportare i tipi che lo attraversano, e qui avrebbe significato rendere pubblico l'intero AST.

`internal/ocamlrand` usa la regola speciale di Go sulle cartelle `internal/`: è importabile solo dal codice di questo modulo. È un dettaglio implementativo che non voglio diventi API.

## Tipi somma: interfacce + type switch

OCaml descrive l'AST con i variant type (`Terminal | Sel | Fold | ...`). Go non li ha; l'idioma è un'interfaccia con un metodo marcatore non esportato (`isAtom0()`), implementata da un insieme chiuso di struct, e consumata con un `switch a := a.(type)`. Il metodo non esportato impedisce ad altri package di aggiungere casi. In PHP faresti qualcosa di simile con un'interfaccia e `match (true) { $a instanceof ... }`, oppure con le enum.

## Due alberi, come l'originale

Il parser produce `atom0/seq0/prod0` (Absyn0 nell'originale), il preprocessore li trasforma in `atom1/seq1/prod1` (Absyn1) dove unfolding e permutazioni sono già espansi. Il generatore lavora solo sul secondo. Tenere due tipi distinti invece di uno solo con campi opzionali fa sì che il compilatore impedisca di generare da un albero non preprocessato.

## Grammar immutabile, Generator con lo stato

Nell'originale i contatori della selezione "shuffle" sono `int ref` dentro l'albero. In Go li ho spostati nel `Generator` (uno slice indicizzato da un id assegnato a ogni sequenza). Risultato: una `*Grammar` non cambia mai dopo `Parse`, quindi la puoi caricare una volta e usarla da mille goroutine (ad esempio in un handler HTTP); ogni goroutine si crea il suo `Generator`, che è economico. C'è un test con `-race` che lo verifica. È lo stesso ragionamento per cui in Laravel non metteresti stato mutabile in un singleton del container.

## Functional options

`g.NewGenerator(polygen.WithSeed(42), polygen.WithLabels("pl"))`. Go non ha argomenti con nome né valori di default; le alternative sono una struct di config o le "functional options". Ho scelto le seconde perché i default (seed casuale, shuffle attivo) restano impliciti, e aggiungere opzioni in futuro non rompe nessuna chiamata esistente.

## Interfacce implicite: `Source`

`Source` richiede solo `Intn(n int) int`. `*math/rand.Rand` la soddisfa già senza dichiararlo: in Go un tipo implementa un'interfaccia semplicemente avendo i metodi giusti (niente `implements`). Per questo l'interfaccia la definisce chi la *usa* (il motore), non chi la implementa.

## Il PRNG di OCaml

Per avere lo stesso output dell'originale con `-seed`, non basta seguire lo stesso algoritmo: servono gli stessi numeri casuali. `internal/ocamlrand` riproduce bit per bit `Random` di OCaml 4 (Fibonacci ritardato con inizializzazione via MD5). Inoltre il preprocessore genera le alternative nello stesso ordine dell'originale (anche dove l'originale fa cose curiose, come le alternative posizionali elencate dall'ultima alla prima), e il generatore visita gli atomi da sinistra a destra come `List.map` di OCaml.

## Errori: `error` all'esterno, panic/recover all'interno

L'API pubblica restituisce `error` come ogni libreria Go. Dentro parser, checker e generatore però l'errore va propagato da una ricorsione profonda: passare `err` su per venti livelli renderebbe il codice illeggibile. Uso quindi un `panic(bail{...})` interno, recuperato da un `defer/recover` al bordo dell'API che lo trasforma in `error`. È un idioma accettato (lo usano `encoding/json` e `text/template`) purché il panic non esca mai dal package; i panic di altro tipo vengono rilanciati, così i veri bug non vengono nascosti.

`*Error` porta la posizione (`Loc`) e i warning emessi prima dell'errore; si estrae con `errors.As`, l'equivalente Go del `catch (SpecificException $e)`.

## Parser a discesa ricorsiva invece di yacc

L'originale usa ocamlyacc. In Go esiste `goyacc`, ma un parser scritto a mano per una grammatica così piccola è più leggibile, più facile da debuggare, e non richiede un passo di generazione del codice. Gli unici punti delicati sono i conflitti che yacc risolveva da solo, replicati esplicitamente e commentati (ad esempio `(import "x" ...)` dentro una sotto-produzione).

## Generics, con parsimonia

`env[T]` è l'unico tipo generico: lo stesso scope a catena serve al checker (con valori diversi in due passate) e al preprocessore. Prima dei generics (Go 1.18) avrei usato `any` e type assertion.

## Una trappola di Go: `append` e l'aliasing

Nel checker uso `append(uids[:len(uids):len(uids)], id)` invece di `append(uids, id)`. Il terzo indice limita la capacità dello slice, così `append` è costretto a copiare. Senza, due rami della ricorsione potrebbero scrivere nello stesso array sottostante e vedersi a vicenda gli id. In PHP gli array sono copiati in scrittura e questo problema non esiste.

## CLI testabile

`main` fa solo `os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))`. Tutta la logica sta in `run`, che riceve argomenti e writer: si testa senza lanciare processi. Il package `flag` standard si ferma al primo argomento che non è un'opzione, mentre l'originale accetta opzioni e file in qualunque ordine; per questo `run` richiama `Parse` in un ciclo.

## Test

I file `*.golden` in `testdata/` sono stati prodotti dall'eseguibile OCaml originale. I test confrontano byte per byte output con seed, output con shuffle e grammatica preprocessata (`-pre`). È il modo più diretto di dimostrare la parità, e protegge da regressioni future.
