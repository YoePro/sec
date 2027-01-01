package assembly

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// The operand classes that every target with inline assembly has.
// Rules: rules/platform/inline_assembly.md — § 158.7.
const (
	RegisterOperand  = "reg"
	ImmediateOperand = "imm"
	MemoryOperand    = "mem"
	AddressOperand   = "addr"
)

// OperandClass says whether a constraint name is an operand class and not the
// name of a register.
// Rules: rules/platform/inline_assembly.md — § 158.7.
func OperandClass(name string) bool {
	return name == RegisterOperand || name == ImmediateOperand || name == MemoryOperand || name == AddressOperand
}

// Alias is what {name} stands for in a template.
type Alias struct {
	// Class is an operand class or a register, or "" for a symbol.
	Class string
	// Callable says that a symbol is code.
	Callable bool
	// Value is the value of an immediate.
	Value *big.Int
}

// Contract is what the sections of a structured asm say about its template.
// The zero value is the contract of a plain asm.
// Rules: rules/platform/inline_assembly.md — § 158.
type Contract struct {
	Aliases map[string]Alias
	// Stack is the largest extra stack in bytes, or nil without a contract.
	Stack *big.Int
	// NoReturn says that the asm never reaches its end.
	NoReturn bool
}

// Placeholder is one {alias} of a declared alias.
type Placeholder struct {
	Alias      string
	Start, End int
}

// Placeholders finds the declared aliases in a text. Other braces belong to
// the assembler.
// Rules: rules/platform/inline_assembly.md — § 158.7.
func (c Contract) Placeholders(text string) []Placeholder {
	var found []Placeholder
	for at := 0; at < len(text); at++ {
		if text[at] != '{' {
			continue
		}
		end := strings.IndexByte(text[at:], '}')
		if end < 0 {
			break
		}
		if name := text[at+1 : at+end]; name != "" {
			if _, declared := c.Aliases[name]; declared {
				found = append(found, Placeholder{Alias: name, Start: at, End: at + end + 1})
				at += end
			}
		}
	}
	return found
}

// wholeAlias is the alias that an operand consists of.
func (c *checker) wholeAlias(operand string) (string, Alias, bool) {
	if len(operand) < 3 || operand[0] != '{' || operand[len(operand)-1] != '}' {
		return "", Alias{}, false
	}
	name := operand[1 : len(operand)-1]
	alias, declared := c.contract.Aliases[name]
	return name, alias, declared
}

// RegisterWidths are the widths of a value that the compiler may keep in a
// register of its own choice, or nil when the target has no such register.
// Rules: rules/platform/inline_assembly.md — §§ 18–20, 24, 158.7.
func (t Target) RegisterWidths(float bool) []int64 {
	switch family := t.family(); {
	case float && family == arm && (t.Arch == "cortex-m0" || t.Arch == "cortex-m3"), float && family == riscv, family == noFamily:
		return nil
	case float && t.Arch == "cortex-m4":
		return []int64{32}
	case float:
		return []int64{32, 64}
	case family == x86:
		return []int64{8, 16, 32, 64}
	case family == a64:
		return []int64{32, 64}
	}
	return []int64{t.PointerBits()}
}

// PointerBits is the width of an address of the target.
// Rules: rules/platform/inline_assembly.md — § 26.
func (t Target) PointerBits() int64 {
	if t.family() == arm || t.Arch == "riscv32" {
		return 32
	}
	return 64
}

// immediateRange is the range of an immediate in one place of an instruction.
// It is the width of a register unless the instruction is known to take less;
// the assembler checks the encoding of every instruction.
// Rules: rules/platform/inline_assembly.md — § 158.7.
func (c *checker) immediateRange(name string, operands []string) (low, high *big.Int) {
	bits := func(signed, unsigned int64) (*big.Int, *big.Int) {
		one := big.NewInt(1)
		low := big.NewInt(0)
		if signed > 0 {
			low = new(big.Int).Neg(new(big.Int).Lsh(one, uint(signed-1)))
		}
		return low, new(big.Int).Sub(new(big.Int).Lsh(one, uint(unsigned)), one)
	}
	first := ""
	if len(operands) != 0 {
		first = strings.ToLower(operands[0])
	}
	switch c.family() {
	case x86:
		switch {
		case matches(`^movabs`, name):
			return bits(64, 64)
		case matches(`^(sh[lr]|sa[lr]|ro[lr]|rc[lr])[bwlq]?$|^int$`, name):
			return bits(0, 8)
		case matches(`^(mov|add|sub|adc|sbb|and|or|xor|cmp|test|imul|push)b$`, name):
			return bits(8, 8)
		case matches(`^(mov|add|sub|adc|sbb|and|or|xor|cmp|test|imul|push)w$`, name):
			return bits(16, 16)
		case matches(`^(mov|add|sub|adc|sbb|and|or|xor|cmp|test|imul|push)l$`, name):
			return bits(32, 32)
		case matches(`^(add|sub|adc|sbb|and|or|xor|cmp|test|imul|push)q$`, name):
			return bits(32, 31)
		}
	case a64:
		wide := !matches(`^\{|^w`, first)
		switch {
		case matches(`^(svc|hvc|smc|brk|hlt|udf)$`, name):
			return bits(0, 16)
		case matches(`^(lsl|lsr|asr|ror)$`, name) && wide:
			return bits(0, 6)
		case matches(`^(lsl|lsr|asr|ror)$`, name) && strings.HasPrefix(first, "w"):
			return bits(0, 5)
		case matches(`^mov[zkn]$`, name):
			return bits(0, 16)
		}
	case arm:
		if matches(`^(lsl|ror)s?$`, name) {
			return bits(0, 5)
		}
	case riscv:
		switch {
		case matches(`^(addi|andi|ori|xori|slti|sltiu|addiw)$`, name):
			return bits(12, 11)
		case matches(`^(slli|srli|srai)$`, name) && c.PointerBits() == 64:
			return bits(0, 6)
		case matches(`^(slli|srli|srai|slliw|srliw|sraiw)$`, name):
			return bits(0, 5)
		case matches(`^(lui|auipc)$`, name):
			return bits(0, 20)
		}
	}
	return bits(c.PointerBits(), c.PointerBits())
}

// placeholders checks how a statement uses the aliases. Each must stand for an
// operand, and an immediate must fit its instruction.
// Rules: rules/platform/inline_assembly.md — § 158.7.
func (c *checker) placeholders(statement Statement, operands []string) {
	for _, place := range c.contract.Placeholders(statement.Name) {
		c.add(BadTemplate, statement.Offset+place.Start, place.End-place.Start, fmt.Sprintf("{%s} stands where an instruction is expected", place.Alias), "An alias stands for an operand. Write the instruction before it.")
	}
	for _, place := range c.contract.Placeholders(statement.Operands) {
		alias := c.contract.Aliases[place.Alias]
		if alias.Value == nil {
			continue
		}
		if low, high := c.immediateRange(statement.Name, operands); alias.Value.Cmp(low) < 0 || alias.Value.Cmp(high) > 0 {
			c.add(InvalidImmediate, statement.OperandOffset+place.Start, place.End-place.Start,
				fmt.Sprintf("%s takes an immediate from %s to %s, but %s is %s", statement.Name, low, high, place.Alias, alias.Value), "Use a value in the range, or pass it in a register with reg.")
		}
	}
}

// aliasCall checks a call to {name}. It says whether the operand is an alias.
// Rules: rules/platform/inline_assembly.md — § 158.2.
func (c *checker) aliasCall(kind flow, statement Statement, target string) bool {
	name, alias, declared := c.wholeAlias(target)
	if !declared {
		return false
	}
	switch {
	case kind == branches:
		c.add(ControlFlow, statement.Offset, len(statement.Name), fmt.Sprintf("%s goes to %s outside this asm", statement.Name, name), "Jump only to labels in the same template. Call the function instead.")
	case alias.Class != "":
		c.add(ControlFlow, statement.Offset, len(statement.Name), fmt.Sprintf("%s calls %s, which is not a symbol", statement.Name, name), "Declare the function under symbols, or use the target's instruction for a call to an address.")
	case !alias.Callable:
		c.add(ControlFlow, statement.Offset, len(statement.Name), fmt.Sprintf("%s calls %s, which is data", statement.Name, name), "Call a function.")
	case !slices.Contains(c.facts.CalledSymbols, name):
		c.facts.CalledSymbols = append(c.facts.CalledSymbols, name)
	}
	return true
}
