# Frågor till ägaren

Mindre frågor som dykt upp under arbetet. Större semantiska beslut ligger
i `missing-decisions.yaml`. Varje fråga säger vad jag har gjort så länge, så
att inget arbete står stilla. Besvarade frågor tas bort.

## Öppna

### 23. Exempelnamnet `Context` i `ffi.md` § 17

Exemplet `extern "C" type Context struct` går inte att skriva i ett program:
`Context` är namnet på kompilatorns egen typ och får inte deklareras om.

**Så länge:** regeln är oförändrad, och kompilatorn säger ifrån om namnet.
**Mitt förslag:** byt namnet i exemplet till `Session`.

### 24. Utelämnade värden och standardvärde i C-enum

```sec
extern "C" type Color enum { Red = 1, Green, Blue, }
```

I C blir `Green` 2. I Sec upprepar ett utelämnat värde uttrycket före, så där
blir `Green` 1. Regelboken säger inte vad som gäller för `extern "C"`.

**Så länge:** kompilatorn säger ifrån när C och Sec ger olika värden och talar
om vilket värde C ger. `enum { A, B, C }` går bra, för där är de överens.
**Mitt förslag:** behåll det så. Alternativet är att C-enum räknar som C.

En C-enum har inte heller något standardvärde, precis som C-strukturer (§ 16).
Den som vill ha ett skriver `On default = 1`. Säg till om första medlemmen ska
gälla även här.

### 25. Vad gäller när man skapar en C-union?

`ffi.md` § 18 sade inte hur en C-union skapas:

```sec
extern "C" type Value union {
    integer: c::int,
    real:    c::double,
}

let value := Value { real: 1.5 }
```

**Så länge:** exakt en medlem skrivs, resten av minnet blir noll. Två
medlemmar, ingen medlem eller `annan...` är fel (`S1320`). Unionen har inget
standardvärde och ingen `==`, eftersom ingen vet vilken medlem som gäller.
**Mitt förslag:** behåll det så. C låter resten av minnet vara obestämt; noll
gör att en läsning av fel medlem alltid ger samma svar.

### 26. Får en metod med MLIR-kropp ändra sin mottagare?

En metods rätt att ändra `self` läses ur kroppen. En MLIR-kropp kan kompilatorn
inte läsa, och `mut fn` är inte tillåtet i `impl`:

```sec
impl Counter {
    unsafe fn Bump() void mlir { ... }   // får den skriva genom %self?
}
```

**Så länge:** mottagaren är skrivskyddad. Den som vill ändra värdet skriver en
fristående funktion med `ref mut`-parameter.
**Mitt förslag:** behåll det så. Alternativet är att tillåta `mut` på just
sådana metoder.

### 27. Heter flaggan rätt i `sec fmt --mlir-formatter <program>`?

Formateraren rör inte MLIR-text. Regeln säger att uttrycklig formatering lämnas
till MLIR-verktyg, men inte hur man ber om den. Flaggan namnger ett program som
läser texten på standard in och skriver den på standard ut.

**Mitt förslag:** behåll det så.

### 28. Vad får `@noAlloc` anta om ett funktionsvärde som tar slut?

En closure kan äga ett värde vars `free` allokerar eller blockerar. Typen
`fn() int` säger inget om det:

```sec
@noAlloc
fn Drop(f: fn() int) void { }     // f tar slut här
```

Att *anropa* ett okänt funktionsvärde räknas redan som okänt och är fel under
`@noAlloc`, `@noPanic` och `@noBlock`. Att bara låta det ta slut godtas i dag,
fast det kan köra en `free`.

**Så länge:** det godtas.
**Mitt förslag:** räkna det som okänt, precis som anropet och som ett värde av en
okänd typ `T`. Då blir `Drop` ett fel, om inte värdet är känt eller tas emot som
`ref fn() int`. Alternativet är att förbjuda att en closure som äger ett sådant
värde lämnar sin funktion under typen `fn() int`.

### 29. Vad får tilldelas ett C-bitfält?

Ett värde som inte ryms skulle tyst kapas i C. Därför kräver tilldelningen att
kompilatorn kan bevisa att värdet ryms, och `+=` på ett bitfält är inte tillåtet.
Så fungerar registerfält redan.

```sec
status.mode = 5              // ryms i bit[12]
status.mode = value          // fel, om inte value är bevisat inom 0..4095
status.mode += 1             // fel
```

**Så länge:** samma regler som för registerfält.
**Mitt förslag:** behåll det så. Alternativet är en kontroll vid körning, som ger
panik när värdet inte ryms.

### 30. Räknas ett argument som ett levande lån under anropet?

Ett anrop får inte skriva en `static let mut` som anroparen fortfarande lånar
(MD-158). I dag räknas bara lån som används *efter* anropet. Ett lån som skapas
som argument räknas inte:

```sec
fn Set(box: ref mut Box) void {
    box.value = 1
    Counter.value = 2        // samma lagring som box
}

Set(ref mut Counter)         // godtas i dag
callback(ref Counter)        // godtas i dag
```

**Så länge:** båda godtas.
**Mitt förslag:** den första blir ett fel, eftersom `Set` bevisligen skriver
`Counter`. Den andra förblir tillåten. Annars kan man aldrig skicka en referens
till en föränderlig static till ett okänt eller främmande anrop.

### 31. Vad händer när steget i en `for`-loop visar sig vara noll under körning?

Regeln säger att steget inte får vara noll (`flowcontrol_for.md` § 26), och en
konstant nolla är redan ett kompileringsfel. Den säger inte vad som händer när
värdet är känt först under körning:

```sec
for value in 0..10 step delta {     // delta råkar vara 0
    Process(value)
}
```

**Så länge:** programmet får panik (`BoundsFailure`) före det första varvet. Kan
kompilatorn bevisa att steget inte är noll, till exempel inuti `if delta > 0`,
finns ingen kontroll, och då godtas loopen även i en `@noPanic`-funktion.
**Mitt förslag:** behåll det så. Alternativet är att loopen gör noll varv, men då
döljs ett fel. `shaped-types.md` har redan samma tanke: där är ett nollsteg
under körning ett `RangeError`.

### 32. Hur stänger man av en CPU-funktion, och vad heter nyckeln för CPU-anpassning?

`cpu = "x86-64-v3"` och `features = ["aes"]` fungerar nu i `[variant.*]` och
`[target.*]` (`projects.md` § 19(7a)). Regelboken beskriver två saker till, men
säger inte hur de skrivs i manifestet (`platform_model.md` §§ 6.3–6.4):

1. Att stänga av en funktion som processorn har.
2. `TuneCPU`: att anpassa koden för en processor utan att kräva dess
   instruktioner.

**Så länge:** kompilatorn kan räkna ut båda, men inget i manifestet når dem.
**Mitt förslag:** `disabled_features = ["avx2"]` och `tune_cpu = "raptorlake"`,
samt `--tune-cpu` på kommandoraden. Alternativet för det första är ett
minustecken i samma lista: `features = ["aes", "-avx2"]`.

### 33. Vad ska `net/url` göra när minnet tar slut i funktioner som inte kan ge fel?

Regelboken ger flera funktioner en returtyp utan fel, trots att de måste skapa
ny text: `Path.FromDecoded`, `Path.Normalize`, `QueryParams.Add`, `URL.Resolve`,
`Redacted` med flera (`std-net-url.md` §§ 11–15).

**Så länge:** de får panik med texten "net/url: allocation failed".
**Mitt förslag:** behåll det för `Redacted`, men låt de andra returnera
`Result[..., CollectionError]`, så att servrar kan hantera felet. Det ändrar det
publika gränssnittet, så det är ditt beslut.

### 34. Får en annan modul skapa en tom `Env` med `let mut miljö: env.Env`?

`std-os-env.md` § 4.2 säger att en `Env` är tom från början. Det fungerar i
modulen `env`, men från en annan modul säger kompilatorn "field _entries on
env.Env is not accessible", eftersom fältet är privat.

**Så länge:** koden använder `env.Env.FromEntries(...)`.
**Mitt förslag:** tillåt det när alla privata fält har ett standardvärde. Den som
skriver koden nämner ju aldrig fälten. Vill en typ förbjuda det kan den ha en
egen `init`.

### 35. Godkänner du förslaget till `os/dirs`?

`std-os-dirs.md` § 4 har nu ett förslag: `Home`, `Config`, `Cache`, `Data` och
`Temporary`, var och en med en form som läser processens miljö och en som läser
en given `Env`. På Linux följer de XDG-standarden.

**Så länge:** det är märkt som utkast.
**Mitt förslag:** godkänn det, och vänta med `State` och `Runtime`.

### 36. Får kompilatorns startkod spara programmets argument åt `os/env`?

`std-os-env.md` § 7 säger att argumenten ska vara de som programmet startades
med. De får alltså inte läsas från något som kan ändras, som
`/proc/self/cmdline`. Det säkra är att den genererade `main` sparar `argc` och
`argv` innan `main()` i Sec körs (STDLIB-000069).

**Så länge:** `Arguments()` är inte implementerad.
**Mitt förslag:** ja, men bara i program som använder dem, så att andra program
inte blir större.

### 37. Får ett program med `mode = "noalloc"` använda `Arena.New` på eget minne?

Programmet har en egen `byte[64]`, gör en Arena av den med `Arena.FromBuffer`
och anropar `New`. Ingen heap behövs. Reglerna pekar åt två håll:

- `target_profiles.md` § 41(8) säger att `Arena.FromBuffer` behåller sitt
  kontrakt "in every mode".
- `arena.md` § 116(3) säger att profilen får avvisa `New` och `Alloc` även när
  minnet redan är reserverat.

**Så länge:** `FromBuffer` är tillåtet, men `New` och `Alloc` avvisas under
`noalloc`, som förut. Utan vald `mode` fungerar de, även på bare metal.
**Mitt förslag:** tillåt dem. `noalloc` betyder då "ingen heap", och den som vill
förbjuda all allokering skriver `@noAlloc` på funktionen.

### 38. Ligger regelboken för regex på rätt plats?

Regex-besluten säger att språket ska ha en egen regelbok men inte var den ska
ligga. Jag har lagt den som `rules/library/regex.md`, bredvid
`core-library.md`, eftersom den även omfattar kärnans typer och operationer.

**Så länge:** den ligger där, och övriga böcker pekar dit.
**Mitt förslag:** behåll den. `rules/types/` passar om du ser regex främst som
typkontrakt.
