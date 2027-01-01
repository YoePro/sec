package assembly

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Rule is the part of the ordinary asm contract that a template breaks.
type Rule uint8

const (
	// BadTemplate is text whose end the scanner cannot find.
	BadTemplate Rule = iota + 1
	// ForbiddenDirective changes the object file, the build inputs, the
	// dialect or the enabled instructions.
	ForbiddenDirective
	// ControlFlow leaves the operation another way than past its end.
	ControlFlow
	// StackEffect changes the stack pointer.
	StackEffect
	// UndeclaredSymbol names a symbol that the compiler does not know about.
	UndeclaredSymbol
	// Unavailable needs a CPU feature or a privilege the plan does not have.
	Unavailable
	// InvalidImmediate is a constant that its instruction cannot hold.
	InvalidImmediate
	// Returns reaches the end of an asm that says noreturn.
	Returns
)

// Violation is one broken rule at a place in the template.
type Violation struct {
	Rule          Rule
	Offset, Width int
	Message, Help string
}

// Facts are what a template says about itself. They are never a proof that the
// operation lacks an effect.
// Rules: rules/platform/inline_assembly.md — §§ 16, 81, 90, 105.
type Facts struct {
	// Calls says that the template calls code at a run-time address.
	Calls bool
	// RawEncoding says that the template holds instructions as data.
	RawEncoding bool
	// CalledSymbols are the declared symbol aliases that the template calls.
	CalledSymbols []string
}

// localDirectives are the directives that stay inside one operation.
// Rules: rules/platform/inline_assembly.md — §§ 87–89.
var localDirectives = map[string]bool{
	".byte": true, ".short": true, ".hword": true, ".word": true, ".long": true, ".int": true, ".quad": true, ".xword": true, ".dword": true, ".half": true,
	".2byte": true, ".4byte": true, ".8byte": true, ".inst": true, ".inst.n": true, ".inst.w": true, ".insn": true,
	".ascii": true, ".asciz": true, ".string": true, ".zero": true, ".skip": true, ".space": true, ".fill": true,
	".align": true, ".balign": true, ".p2align": true, ".set": true, ".equ": true, ".rept": true, ".endr": true,
}

var alignments = map[string]bool{".align": true, ".balign": true, ".p2align": true, ".rept": true, ".endr": true, ".set": true, ".equ": true}

// directiveReasons explain the common forbidden directives.
// Rules: rules/platform/inline_assembly.md — §§ 10, 83–85, 92.
func directiveReason(name string) string {
	for _, group := range []struct{ reason, names string }{
		{"declares a symbol of the object file; Sec declarations own names, visibility and linkage", ".global .globl .weak .weak_definition .hidden .protected .internal .local .comm .lcomm .type .size .symver .equiv .private_extern .thumb_func .extern .def .endef .scl"},
		{"chooses where code is placed; the compiler's link plan owns sections and layout", ".section .text .data .bss .rodata .pushsection .popsection .previous .subsection .org .ltorg .pool"},
		{"reads a file that the build does not know about; name build inputs in the project", ".include .incbin"},
		{"writes debug or unwind data, which the compiler owns", ".file .loc .line .ident .version .fnstart .fnend .save .pad .setfp .personality .cantunwind"},
		{"switches the assembler's dialect; the target has one", ".intel_syntax .att_syntax .code16 .code16gcc .code32 .code64 .code .arm .thumb .syntax .altmacro"},
		{"enables instructions that the build has not; select them with the project's CPU features", ".arch .arch_extension .cpu .fpu .option .attribute .eabi_attribute"},
		{"changes the assembler's state after this operation", ".macro .endm .purgem .eval .undef"},
	} {
		if slices.Contains(strings.Fields(group.names), name) {
			return group.reason
		}
	}
	if strings.HasPrefix(name, ".cfi_") || strings.HasPrefix(name, ".seh_") {
		return "writes debug or unwind data, which the compiler owns"
	}
	return "is not one of the directives known to stay inside one asm operation"
}

type checker struct {
	Target
	Template
	contract   Contract
	facts      Facts
	violations []Violation
}

// Check reports every use of a form that an ordinary asm operation may not
// have. An instruction that the target does not know is left to its assembler.
// Rules: rules/platform/inline_assembly.md — §§ 10, 62–70, 72–93.
func (t Target) Check(text string) (Facts, []Violation) {
	return t.CheckContract(text, Contract{})
}

// CheckContract checks a template against the sections of its asm. A section
// permits only what it declares.
// Rules: rules/platform/inline_assembly.md — §§ 10, 62–70, 72–93, 158.
func (t Target) CheckContract(text string, contract Contract) (Facts, []Violation) {
	check := &checker{Target: t, Template: t.scan(text, contract), contract: contract}
	if t.family() == noFamily {
		return Facts{}, nil
	}
	if check.Unterminated >= 0 {
		check.add(BadTemplate, check.Unterminated, 1, "the template has an open comment or string", "Close it, so that the compiler and the assembler read the same statements.")
	}
	for _, label := range check.Labels {
		if !numeric(label.Name) && !strings.HasPrefix(label.Name, ".L") {
			check.add(ForbiddenDirective, label.Offset, len(label.Name), fmt.Sprintf("label %s would become a symbol of the object file", label.Name), "Use a numeric label such as 1: or a name that starts with .L.")
		}
	}
	for index, statement := range check.Statements {
		if strings.HasPrefix(statement.Name, ".") {
			check.directive(index, statement)
			continue
		}
		check.instruction(index, statement)
	}
	check.stackPath()
	if contract.NoReturn && check.Unterminated < 0 && check.reachesEnd() {
		check.add(Returns, max(len(strings.TrimRight(text, " \t\r\n"))-1, 0), 1, "the asm says noreturn but continues past its end", "End it with a jump to a local label, or remove noreturn.")
	}
	slices.SortStableFunc(check.violations, func(left, right Violation) int { return left.Offset - right.Offset })
	return check.facts, check.violations
}

func (c *checker) add(rule Rule, offset, width int, message, help string) {
	c.violations = append(c.violations, Violation{Rule: rule, Offset: offset, Width: width, Message: message, Help: help})
}

func numeric(text string) bool {
	return text != "" && strings.Trim(text, "0123456789") == ""
}

func (c *checker) directive(index int, statement Statement) {
	if !localDirectives[statement.Name] {
		c.add(ForbiddenDirective, statement.Offset, len(statement.Name), fmt.Sprintf("directive %s %s", statement.Name, directiveReason(statement.Name)), "An asm operation holds instructions, local labels, data and alignment only.")
		return
	}
	operands := splitOperands(statement.Operands)
	c.placeholders(statement, operands)
	if statement.Name == ".set" || statement.Name == ".equ" {
		if len(operands) == 0 || !strings.HasPrefix(operands[0], ".L") {
			c.add(ForbiddenDirective, statement.Offset, len(statement.Name), "the assignment would become a symbol of the object file", "Give a local assembler name that starts with .L.")
			return
		}
		operands = operands[1:]
	}
	if !alignments[statement.Name] {
		c.facts.RawEncoding = true
	}
	for _, operand := range operands {
		if !strings.HasPrefix(operand, `"`) {
			c.symbols(index, statement, operand)
		}
	}
}

func (c *checker) instruction(index int, statement Statement) {
	operands := splitOperands(statement.Operands)
	c.placeholders(statement, operands)
	before := len(c.violations)
	if c.controlFlow(index, statement, operands); len(c.violations) != before {
		return
	}
	if (c.contract.Stack == nil || statement.Name == "msr") && c.changesStack(statement.Name, operands) {
		c.add(StackEffect, statement.Offset, len(statement.Name), fmt.Sprintf("%s changes the stack pointer", statement.Name), "The compiler owns the stack frame and may keep values where the asm would write. Use a register or a Sec local variable, or declare the largest extra stack in bytes with stack:. A clobber does not permit it.")
	}
	if c.Hosted && c.privileged(statement.Name, operands) {
		c.add(Unavailable, statement.Offset, len(statement.Name), fmt.Sprintf("%s needs machine privilege, which programs for %s do not have", statement.Name, c.Target), "Use a service of the operating system. unsafe gives no privilege.")
	}
	if feature := c.feature(statement.Name, statement.Operands); !c.Has(feature) {
		c.add(Unavailable, statement.Offset, len(statement.Name), fmt.Sprintf("%s needs the CPU feature %s, which the build for %s does not have", statement.Name, feature, c.Target), fmt.Sprintf("Select a CPU that has it or enable %s in the project; asm cannot enable it.", feature))
	}
	for _, operand := range c.symbolOperands(statement.Name, operands) {
		c.symbols(index, statement, operand)
	}
}

type flow uint8

const (
	falls flow = iota
	returns
	interruptReturns
	branches // to the last operand
	jumpsIndirectly
	calls // the last operand
	callsIndirectly
)

func (c *checker) controlFlow(index int, statement Statement, operands []string) {
	last := ""
	if len(operands) != 0 {
		last = operands[len(operands)-1]
	}
	reject := func(message, help string) {
		c.add(ControlFlow, statement.Offset, len(statement.Name), message, help)
	}
	switch kind := c.flow(statement.Name, operands); kind {
	case returns:
		reject(fmt.Sprintf("%s would leave the function without its cleanup", statement.Name), "Let the asm end and write return in Sec.")
	case interruptReturns:
		reject(fmt.Sprintf("%s returns from an interrupt or a system call", statement.Name), "The compiler makes the entry and return code of handlers. Let the asm end and return in Sec.")
	case jumpsIndirectly:
		reject(fmt.Sprintf("%s jumps to an address that is not a label in this asm", statement.Name), "Jump only to labels in the same template.")
	case callsIndirectly:
		c.facts.Calls = true
	case branches, calls:
		if c.aliasCall(kind, statement, last) {
			return
		}
		if c.localTarget(index, last) {
			if kind == calls && c.family() == x86 && c.contract.Stack == nil {
				c.add(StackEffect, statement.Offset, len(statement.Name), fmt.Sprintf("%s pushes a return address that the asm cannot remove", statement.Name), "Use a jump to the label.")
			}
			return
		}
		if local(last) {
			reject(fmt.Sprintf("%s goes to label %s, which this asm does not define in that direction", statement.Name, last), "Define the label in the same template.")
			return
		}
		if kind == calls && c.symbolIn(last) != "" {
			return // reported as an undeclared symbol
		}
		reject(fmt.Sprintf("%s goes to %s outside this asm", statement.Name, last), "Jump only to labels in the same template, and call functions from Sec.")
	}
}

var localReference = regexp.MustCompile(`^[0-9]+[fbFB]$`)

func local(target string) bool {
	return localReference.MatchString(target) || strings.HasPrefix(target, ".L")
}

// localTarget says whether a label exists in the template in the direction the
// reference says. Another asm of the same function could define it otherwise.
func (c *checker) localTarget(index int, target string) bool {
	if target == "." {
		return true
	}
	name, direction := target, byte(0)
	if localReference.MatchString(target) {
		name, direction = target[:len(target)-1], target[len(target)-1]|0x20
	}
	return slices.ContainsFunc(c.Labels, func(label Label) bool {
		return label.Name == name && (direction == 0 || (direction == 'b') == (label.Index <= index))
	})
}

func (c *checker) flow(name string, operands []string) flow {
	last := ""
	if len(operands) != 0 {
		last = operands[len(operands)-1]
	}
	joined := strings.ToLower(strings.Join(operands, ","))
	switch c.family() {
	case x86:
		switch {
		case matches(`^(iret[lqdw]?|sysret[lq]?|sysexit[lq]?|uiret|rsm|eret[us])$`, name):
			return interruptReturns
		case matches(`^(l?ret[lqwf]?|retf[lqw]?)$`, name):
			return returns
		case matches(`^l?call[lqw]?$`, name):
			if strings.HasPrefix(last, "*") {
				return callsIndirectly
			}
			return calls
		case name[0] == 'j', strings.HasPrefix(name, "loop"), name == "xbegin", matches(`^ljmp[lqw]?$`, name):
			if strings.HasPrefix(last, "*") {
				return jumpsIndirectly
			}
			return branches
		}
	case a64:
		switch {
		case matches(`^(eret(aa|ab)?|drps)$`, name):
			return interruptReturns
		case matches(`^ret(aa|ab)?$`, name):
			return returns
		case matches(`^(b|bc?\..+|cbn?z|tbn?z)$`, name):
			return branches
		case matches(`^bra(a|b|az|bz)$|^br$`, name):
			return jumpsIndirectly
		case name == "bl":
			return calls
		case strings.HasPrefix(name, "blr"):
			return callsIndirectly
		}
	case arm:
		const condition = `(eq|ne|cs|hs|cc|lo|mi|pl|vs|vc|hi|ls|ge|lt|gt|le|al)?(\.[nw])?$`
		link := matches(`^(lr|r14)$`, strings.ToLower(last))
		switch {
		case matches(`^(rfe|eret)`, name), matches(`^(subs|movs)`+condition, name) && matches(`^(pc|r15),`, joined):
			return interruptReturns
		case matches(`^bx`+condition, name), matches(`^bxj`+condition, name), matches(`^mov`+condition, name) && matches(`^(pc|r15),`, joined):
			if link {
				return returns
			}
			return jumpsIndirectly
		case matches(`^(pop|ldm)`, name) && matches(`[{,\- ](pc|r15)[}, ]`, joined):
			return returns
		case matches(`^blx`+condition, name) && matches(`^(r[0-9]+|ip|lr)$`, strings.ToLower(last)):
			return callsIndirectly
		case matches(`^blx?`+condition, name):
			return calls
		case matches(`^b`+condition, name), matches(`^cbn?z$`, name):
			return branches
		case matches(`^tb[bh]$`, name), matches(`^(pc|r15),`, joined) && !matches(`^(str|cmp|cmn|tst|teq|push)`, name):
			return jumpsIndirectly
		}
	case riscv:
		name = strings.TrimPrefix(name, "c.")
		link := matches(`^(0\((ra|x1)\)|ra|x1)$`, strings.ToLower(last))
		switch {
		case matches(`^(m|s|u|d|mn)ret$`, name):
			return interruptReturns
		case name == "ret":
			return returns
		case name == "jr", name == "jalr" && matches(`^(zero|x0),`, joined):
			if link {
				return returns
			}
			return jumpsIndirectly
		case name == "jalr":
			return callsIndirectly
		case name == "call", name == "jal" && !matches(`^(zero|x0),`, joined):
			return calls
		case matches(`^(j|jal|tail|beq|bne|blt|bge|bltu|bgeu|bgt|ble|bgtu|bleu|b(eq|ne|le|ge|lt|gt)z)$`, name):
			return branches
		}
	}
	return falls
}

// changesStack finds writes to the stack pointer that need a stack contract.
// Rules: rules/platform/inline_assembly.md — §§ 72–76.
func (c *checker) changesStack(name string, operands []string) bool {
	if len(operands) == 0 {
		return matches(`^(push|pop)[af]|^leave|^enter`, name)
	}
	first, last := strings.ToLower(operands[0]), strings.ToLower(operands[len(operands)-1])
	joined := strings.ToLower(strings.Join(operands, ","))
	switch c.family() {
	case x86:
		pointer := func(operand string) bool { return matches(`^%(rsp|esp|sp|spl)$`, operand) }
		switch {
		case matches(`^(push|pop|enter|leave)`, name) && !strings.HasPrefix(name, "popcnt"):
			return true
		case matches(`^(cmp|test|bt)[bwlq]?$`, name):
			return false
		case matches(`^(xchg|xadd|cmpxchg)`, name) && pointer(first):
			return true
		}
		return pointer(last)
	case a64:
		if matches(`\[ *sp *(,[^\]]*)?\] *!`, joined) || matches(`\[ *sp *\] *,`, joined) {
			return true
		}
		return matches(`^w?sp$`, first) && !matches(`^(cmp|cmn|tst|st)`, name) || name == "msr" && matches(`^sp`, first)
	case arm:
		if matches(`^v?(push|pop)`, name) || matches(`^(sp|r13) *!`, first) || matches(`\[ *(sp|r13) *(,[^\]]*)?\] *!|\[ *(sp|r13) *\] *,`, joined) {
			return true
		}
		return matches(`^(sp|r13)$`, first) && !matches(`^(cmp|cmn|tst|teq|str|stm|vstm|ldm|vldm)`, name) || name == "msr" && matches(`^(msp|psp|control)`, first)
	case riscv:
		return matches(`^cm\.(push|pop)`, name) || matches(`^(sp|x2)$`, first) && !matches(`^(c\.)?(f?s[bhwdq](sp)?|b[a-z]+)$`, name)
	}
	return false
}

// privileged knows the instructions that ordinary programs cannot run.
// Rules: rules/platform/inline_assembly.md — §§ 62, 91, 93.
func (c *checker) privileged(name string, operands []string) bool {
	joined := strings.ToLower(strings.Join(operands, ","))
	switch c.family() {
	case x86:
		return matches(`^(hlt|cli|sti|clts|invd|wbinvd|wbnoinvd|invlpg|invpcid|wrmsr|rdmsr|swapgs|monitor|mwait|xsetbv|vm(call|launch|resume|xoff|xon|clear|ptrld|run|load|save)|(in|out)(s?[bwl])?|l(gdt|idt|ldt|tr|msw)[lqw]?)$`, name) ||
			matches(`%(cr|dr|db)[0-9]`, joined)
	case a64:
		return matches(`^(hvc|smc|tlbi|at)$`, name) || matches(`^(msr|mrs)$`, name) && matches(`_el[123]|^daif|^spsel|^sp_|^elr|^spsr|^currentel|,(daif|spsel|currentel)`, joined) ||
			name == "dc" && matches(`^[ic]+sw|^ivac`, joined) || name == "ic" && matches(`^iallu`, joined)
	case arm:
		return matches(`^(cps(id|ie)?|smc|hvc|srs(ia|ib|da|db)?|setend)$`, name) || name == "msr" && matches(`^[cs]psr_[fsx]*c|^(primask|basepri|faultmask|control|msp|psp)`, joined)
	case riscv:
		return matches(`^(wfi|(sfence|hfence|sinval|hinval)\..+)$`, name) || strings.HasPrefix(name, "csr") && matches(`(^|,)(m(status|isa|edeleg|ideleg|ie|tvec|counteren|scratch|epc|cause|tval|ip|hartid|vendorid|archid|impid|cycle|instret)h?|s(status|ie|tvec|counteren|scratch|epc|cause|tval|ip|atp)|pmp[a-z]+[0-9]+)(,|$)`, joined)
	}
	return false
}

// feature names the CPU feature of the instructions whose feature is known, or
// "". Mostly the assembler accepts them whatever the plan says.
// Rules: rules/platform/inline_assembly.md — §§ 91–92.
func (c *checker) feature(name, operands string) string {
	operands = strings.ToLower(operands)
	var table [][2]string
	switch c.family() {
	case x86:
		table = [][2]string{
			{"popcnt", `^popcnt[wlq]?$`}, {"lzcnt", `^lzcnt[wlq]?$`}, {"movbe", `^movbe[wlq]?$`}, {"cx16", `^cmpxchg16b$`}, {"adx", `^ad[co]x[lq]?$`},
			{"bmi", `^(tzcnt[wlq]?|(andn|bextr|blsi|blsmsk|blsr)[lq]?)$`}, {"bmi2", `^(bzhi|mulx|pdep|pext|rorx|sarx|shlx|shrx)[lq]?$`},
			{"sse4.2", `^(crc32[bwlq]?|pcmpgtq|pcmp[ei]str[im])$`}, {"sha", `^sha(1|256)`}, {"vaes", `^vaes.*%[yz]mm`}, {"aes", `^v?aes`}, {"vpclmulqdq", `^vpclmul.*%[yz]mm`},
			{"pclmul", `^v?pclmul`}, {"gfni", `^v?gf2p8`}, {"avx512f", `^[vk].*(%zmm|%k[0-7])`},
			{"sse4.1", `^(blendv?p[sd]|pblend(vb|w)|dpp[sd]|extractps|insertps|movntdqa|mpsadbw|packusdw|pcmpeqq|pextr[bdq]|pinsr[bdq]|phminposuw|pm(ax|in)(sb|sd|ud|uw)|pmov[sz]x[a-z]+|pmuldq|pmulld|ptest|round[sp][sd])$`},
			{"ssse3", `^(pabs[bwd]|palignr|ph(add|sub)(w|d|sw)|pmaddubsw|pmulhrsw|pshufb|psign[bwd])$`}, {"sse3", `^(addsubp[sd]|h(add|sub)p[sd]|lddqu|movddup|movs[hl]dup)$`},
			{"fma", `^vfn?m(add|sub|addsub|subadd)`}, {"f16c", `^vcvt(ph2ps|ps2ph)`},
			{"avx2", `^v(p(broadcast|gather|erm[dq]|erm2i|maskmov|blendd|s[lr]lv|srav)|extracti|inserti|broadcasti|gather|perm(q|d|pd|ps) )`}, {"avx2", `^vp.*%ymm`},
			{"avx", `^v`},
		}
	case a64:
		table = [][2]string{
			{"crc", `^crc32`}, {"dotprod", `^[su]dot `}, {"aes", `^aes(e|d|mc|imc)`}, {"aes", `^pmull2?.*\.1q`}, {"sha2", `^sha(1|256)`},
			{"lse", `^(cas|swp)(a|l|al)?(b|h)?$`}, {"lse", `^casp(a|l|al)?$`}, {"lse", `^(ld|st)(add|clr|eor|set|smax|smin|umax|umin)(a|l|al)?(b|h)?$`},
		}
	}
	if matches(`^(verr|verw|vmfunc|vmread|vmwrite)[lqw]?$`, name) || c.privileged(name, nil) {
		return ""
	}
	for _, entry := range table {
		text := name
		if strings.ContainsAny(entry[1], "% .") {
			text += " " + operands
		}
		if matches(entry[1], text) {
			return entry[0]
		}
	}
	return ""
}

// patterns holds the compiled constant patterns.
var patterns sync.Map

// matches compiles each constant pattern once.
func matches(pattern, text string) bool {
	compiled, known := patterns.Load(pattern)
	if !known {
		compiled, _ = patterns.LoadOrStore(pattern, regexp.MustCompile(pattern))
	}
	return compiled.(*regexp.Regexp).MatchString(text)
}
