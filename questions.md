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
