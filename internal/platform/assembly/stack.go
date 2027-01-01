package assembly

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// stackDepth is the extra stack at one place. An unknown depth proves nothing.
type stackDepth struct {
	bytes   int64
	known   bool
	visited bool
}

// stackPath follows the stack pointer over every path of the template. It
// reports only what is certain: a known depth that breaks the contract, or a
// known end above or below the start. The rest is the programmer's claim.
// Rules: rules/platform/inline_assembly.md — § 158.3.
func (c *checker) stackPath() {
	if c.contract.Stack == nil {
		return
	}
	end := len(c.Statements)
	depths := make([]stackDepth, end+1)
	depths[0] = stackDepth{known: true, visited: true}
	reported := map[int]bool{}
	report := func(index int, message, help string) {
		if !reported[index] && index < end {
			reported[index] = true
			statement := c.Statements[index]
			c.add(StackEffect, statement.Offset, max(len(statement.Name), 1), message, help)
		}
	}
	last := 0
	for work := []int{0}; len(work) != 0; {
		index := work[len(work)-1]
		work = work[:len(work)-1]
		if index == end {
			continue
		}
		statement, depth := c.Statements[index], depths[index]
		operands := splitOperands(statement.Operands)
		next := depth
		if depth.known {
			change, known := c.stackChange(statement.Name, operands)
			next.bytes, next.known = depth.bytes+change, known
			kind := c.flow(statement.Name, operands)
			if kind == calls && c.family() == x86 && c.labelIndex(index, operands) >= 0 {
				change, next.bytes = 8, depth.bytes+8 // the return address stays
				kind = falls
			}
			switch {
			case !known:
			case next.bytes < 0:
				report(index, fmt.Sprintf("%s takes %d bytes that this asm did not put on the stack", statement.Name, -next.bytes), "Those bytes belong to the compiler. Take back only what the asm added.")
				next.known = false
			case change > 0 && big.NewInt(next.bytes).Cmp(c.contract.Stack) > 0:
				report(index, fmt.Sprintf("%s uses %d bytes of extra stack, but the contract says %s", statement.Name, next.bytes, c.contract.Stack), "Raise the value under stack, or use less.")
			case change != 0 && c.family() == a64 && next.bytes%16 != 0:
				report(index, fmt.Sprintf("%s leaves the stack pointer without the 16-byte alignment of %s", statement.Name, c.Target), "Change the stack pointer by a multiple of 16.")
			case (kind == calls || kind == callsIndirectly) && depth.bytes%c.callAlignment() != 0:
				report(index, fmt.Sprintf("%s runs with %d bytes of extra stack, which breaks the %d-byte alignment of a call", statement.Name, depth.bytes, c.callAlignment()), "Keep the extra stack a multiple of the alignment at each call.")
			}
		}
		for _, successor := range c.successors(index, statement, operands) {
			known := &depths[successor]
			switch {
			case !known.visited:
				*known = next
				known.visited = true
			case !known.known || next.known && next.bytes == known.bytes:
				continue
			default:
				known.known = false
			}
			if successor == end {
				last = index
			}
			work = append(work, successor)
		}
	}
	if exit := depths[end]; exit.visited && exit.known && exit.bytes != 0 && end != 0 {
		report(last, fmt.Sprintf("the asm ends with %d bytes left on the stack", exit.bytes), "Restore the stack pointer before the asm ends.")
	}
}

// callAlignment is the stack alignment at a call in the target's ABI.
// Rules: rules/platform/inline_assembly.md — §§ 71, 158.3.
func (c *checker) callAlignment() int64 {
	if c.family() == arm {
		return 8
	}
	return 16
}

// successors are the statements that can run after one statement. The number of
// statements stands for the end of the asm.
func (c *checker) successors(index int, statement Statement, operands []string) []int {
	switch c.flow(statement.Name, operands) {
	case returns, interruptReturns, jumpsIndirectly:
		return nil
	case calls:
		// Nothing returns from a local call, since a return is not allowed.
		if target := c.labelIndex(index, operands); target >= 0 {
			return []int{target}
		}
	case branches:
		var found []int
		if target := c.labelIndex(index, operands); target >= 0 {
			found = append(found, target)
		}
		if c.conditional(statement.Name) {
			found = append(found, index+1)
		}
		return found
	}
	return []int{index + 1}
}

// labelIndex is the statement after the label that a branch names, or -1.
func (c *checker) labelIndex(index int, operands []string) int {
	if len(operands) == 0 {
		return -1
	}
	target := operands[len(operands)-1]
	if target == "." {
		return index
	}
	name, direction := target, byte(0)
	if localReference.MatchString(target) {
		name, direction = target[:len(target)-1], target[len(target)-1]|0x20
	}
	found := -1
	for _, label := range c.Labels {
		switch {
		case label.Name != name:
		case direction == 'b' && label.Index <= index, direction == 0:
			found = label.Index
		case direction == 'f' && label.Index > index:
			return label.Index
		}
	}
	return found
}

// conditional says whether a branch can also continue with the next statement.
func (c *checker) conditional(name string) bool {
	switch c.family() {
	case x86:
		return !matches(`^l?jmp[lqw]?$`, name)
	case a64:
		return name != "b"
	case arm:
		return !matches(`^b(al)?(\.[nw])?$`, name)
	}
	return !matches(`^(c\.)?(j|jal|tail)$`, name)
}

// stackChange is how many bytes a statement adds to the stack, and whether
// that is known.
// Rules: rules/platform/inline_assembly.md — § 158.3.
func (c *checker) stackChange(name string, operands []string) (int64, bool) {
	if strings.HasPrefix(name, ".") || !c.changesStack(name, operands) {
		return 0, true
	}
	joined := strings.ToLower(strings.Join(operands, ","))
	switch c.family() {
	case x86:
		switch {
		case joined == "%rsp":
			return 0, false
		case matches(`^(push|pop)(f|fq|q|w)?$`, name):
			size := int64(8)
			if strings.HasSuffix(name, "w") || matches(`^%([abcd]x|[sd]i|bp|r[0-9]+w)$`, joined) {
				size = 2
			}
			if strings.HasPrefix(name, "pop") {
				size = -size
			}
			return size, true
		case matches(`^(add|sub)q?$`, name):
			if value, ok := c.constant(operands[0], "$"); ok && len(operands) == 2 {
				if strings.HasPrefix(name, "add") {
					value = -value
				}
				return value, true
			}
		case matches(`^leaq?$`, name) && len(operands) == 2:
			if offset, found := strings.CutSuffix(strings.ToLower(operands[0]), "(%rsp)"); found {
				if value, ok := c.constant(offset, ""); ok || offset == "" {
					return -value, true
				}
			}
		}
	case a64, arm:
		if matches(`^(add|sub)s?(\.w)?$`, name) && len(operands) >= 2 && matches(`^(sp|r13)$`, strings.ToLower(operands[0])) {
			if len(operands) == 3 && !matches(`^(sp|r13)$`, strings.ToLower(operands[1])) || len(operands) > 3 {
				return 0, false
			}
			value, ok := c.constant(operands[len(operands)-1], "#")
			if strings.HasPrefix(name, "add") {
				value = -value
			}
			return value, ok
		}
		if c.family() == arm && matches(`^(push|pop)(\.w)?$`, name) {
			count := registerCount(joined)
			if strings.HasPrefix(name, "pop") {
				count = -count
			}
			return 4 * count, count != 0
		}
		if !matches(`^(ldr|str|ldp|stp|vldr|vstr)`, name) {
			return 0, false
		}
		// [sp, #-16]! and [sp], #16
		offset := ""
		if before, found := strings.CutSuffix(strings.ReplaceAll(joined, " ", ""), "]!"); found {
			if _, offset, found = strings.Cut(before, "[sp,"); !found {
				return 0, false
			}
		} else if _, offset, found = strings.Cut(strings.ReplaceAll(joined, " ", ""), "[sp],"); !found {
			return 0, false
		}
		value, ok := c.constant(offset, "#")
		return -value, ok
	case riscv:
		if matches(`^(c\.)?addi(16sp)?$`, name) && len(operands) >= 2 && (len(operands) == 2 || matches(`^(sp|x2)$`, strings.ToLower(operands[1]))) {
			value, ok := c.constant(operands[len(operands)-1], "")
			return -value, ok
		}
	}
	return 0, false
}

// constant reads a number of the assembler or the value of an immediate alias.
func (c *checker) constant(text, marker string) (int64, bool) {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), marker))
	if _, alias, declared := c.wholeAlias(text); declared {
		if alias.Value == nil || !alias.Value.IsInt64() {
			return 0, false
		}
		return alias.Value.Int64(), true
	}
	if strings.Contains(text, "_") {
		return 0, false
	}
	value, err := strconv.ParseInt(text, 0, 64)
	return value, err == nil && value > -1<<40 && value < 1<<40
}

// registerCount counts the core registers of an ARM register list, or gives 0.
func registerCount(list string) int64 {
	list = strings.Trim(strings.ReplaceAll(list, " ", ""), "{}")
	number := func(name string) int64 {
		switch name {
		case "ip":
			return 12
		case "lr":
			return 14
		case "fp":
			return 11
		}
		digits, found := numbered(name, "r", 15)
		value, _ := strconv.ParseInt(digits, 10, 64)
		if !found || value == 13 {
			return -1
		}
		return value
	}
	count := int64(0)
	for _, part := range strings.Split(list, ",") {
		first, last, span := strings.Cut(part, "-")
		if !span {
			last = first
		}
		low, high := number(first), number(last)
		if low < 0 || high < low {
			return 0
		}
		count += high - low + 1
	}
	return count
}

// reachesEnd says whether the asm certainly reaches its end: every path goes
// there over instructions that always continue. An instruction that can stop,
// trap or never come back proves nothing.
// Rules: rules/platform/inline_assembly.md — § 158.4.
func (c *checker) reachesEnd() bool {
	const unknown, no, yes = 0, 1, 2
	state := make([]int, len(c.Statements)+1)
	state[len(c.Statements)] = yes
	var visit func(int) bool
	visit = func(index int) bool {
		if state[index] != unknown {
			return state[index] == yes
		}
		state[index] = no // a loop need not end
		statement := c.Statements[index]
		operands := splitOperands(statement.Operands)
		if !c.alwaysContinues(statement.Name, operands) {
			return false
		}
		next := c.successors(index, statement, operands)
		for _, successor := range next {
			if !visit(successor) {
				return false
			}
		}
		if len(next) != 0 {
			state[index] = yes
		}
		return len(next) != 0
	}
	return visit(0)
}

// alwaysContinues knows the plain register instructions. A memory operand can
// fault or stop the machine.
func (c *checker) alwaysContinues(name string, operands []string) bool {
	if strings.ContainsAny(strings.Join(operands, ","), "([") {
		return matches(`^lea[lqw]?$`, name)
	}
	if c.flow(name, operands) == branches {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return matches(`^\.(p2|b)?align$|^\.(set|equ)$`, name)
	}
	return matches(`^(nop|pause|yield|mov[a-z]*|add[bwlqsi]?|sub[bwlqs]?|and[bwlqsi]?|or[bwlqri]?|xor[bwlqi]?|eor|cmp[bwlq]?|test[bwlq]?|inc[bwlq]?|dec[bwlq]?|not[bwlq]?|neg[bwlqs]?|sh[lr][bwlq]?|sa[lr][bwlq]?|ls[lr]s?|asrs?|li|mv|cl[cd]|st[cd]|mfence|lfence|sfence|dmb|dsb|isb|fence)$`, name)
}
