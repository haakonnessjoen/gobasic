package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

type Token struct {
	Type  string
	Value string
}

func printTokens(tokens []Token) {
	fmt.Fprintln(os.Stderr, "--- TOKEN STREAM ---")
	for i, t := range tokens {
		fmt.Fprintf(os.Stderr, "[%2d] %-10s : %s\n", i, t.Type, t.Value)
	}
	fmt.Fprintln(os.Stderr, "--------------------")
}

func lex(input string) []Token {
	var tokens []Token
	re := regexp.MustCompile(`(\d+)|(PRINT)|(INPUT)|(GOTO)|(END)|"([^"]*)"|([A-Z]+)|(=)|(\+)`)
	matches := re.FindAllStringSubmatch(input, -1)
	for _, m := range matches {
		if m[1] != "" { tokens = append(tokens, Token{"NUM", m[1]}) } else
		if m[2] != "" { tokens = append(tokens, Token{"PRINT", m[2]}) } else
		if m[3] != "" { tokens = append(tokens, Token{"INPUT", m[3]}) } else
		if m[4] != "" { tokens = append(tokens, Token{"GOTO", m[4]}) } else
		if m[5] != "" { tokens = append(tokens, Token{"END", m[5]}) } else
		if m[6] != "" { tokens = append(tokens, Token{"STR", m[6]}) } else
		if m[7] != "" { tokens = append(tokens, Token{"VAR", m[7]}) } else
		if m[8] != "" { tokens = append(tokens, Token{"ASSIGN", m[8]}) } else
		if m[9] != "" { tokens = append(tokens, Token{"PLUS", m[9]}) }
	}
	return tokens
}

type Compiler struct {
	vars        map[string]int
	nextVarAddr int
	curPointer  int
}

func (c *Compiler) move(target int) string {
	diff := target - c.curPointer
	c.curPointer = target
	if diff > 0 { return strings.Repeat(">", diff) }
	return strings.Repeat("<", -diff)
}

func (c *Compiler) getAddr(name string) int {
	if addr, ok := c.vars[name]; ok { return addr }
	addr := c.nextVarAddr
	c.vars[name] = addr
	c.nextVarAddr++
	return addr
}

func main() {
	source := `
10 PRINT "CHAR: "
20 INPUT X
30 X = X + 1
40 PRINT "NEXT: "
50 PRINT X
51 X = X + 1
52 PRINT "\nPLUS: "
60 PRINT X
65 PRINT "\n"
70 GOTO 10
`
	tokens := lex(source)
	printTokens(tokens)

	c := &Compiler{vars: make(map[string]int), nextVarAddr: 4, curPointer: 0}
	
	lineMap := make(map[string]int)
	blocks := make(map[int][]Token)
	var blockIds []int
	blockCounter := 1

	for i := 0; i < len(tokens); {
		if tokens[i].Type == "NUM" {
			lineLabel := tokens[i].Value
			lineMap[lineLabel] = blockCounter
			id := blockCounter
			blockIds = append(blockIds, id)
			blockCounter++
			i++
			for i < len(tokens) && tokens[i].Type != "NUM" {
				blocks[id] = append(blocks[id], tokens[i])
				i++
			}
		} else { i++ }
	}

	var bf strings.Builder
	bf.WriteString("[-]+") 
	bf.WriteString("[") 

	for _, id := range blockIds {
		fmt.Fprintf(os.Stderr, "Generating Block %d...\n", id)
		
		bf.WriteString(c.move(1) + "[-]" + c.move(2) + "[-]" + c.move(3) + "[-]")
		bf.WriteString(c.move(0) + "[")
		bf.WriteString(c.move(1) + "+" + c.move(2) + "+" + c.move(0) + "-]")
		bf.WriteString(c.move(2) + "[" + c.move(0) + "+" + c.move(2) + "-]")
		bf.WriteString(c.move(1) + strings.Repeat("-", id))
		bf.WriteString("+") 
		bf.WriteString(c.move(1) + "[")
		// FIXED: Removed the inline assignment error here
		bf.WriteString(c.move(3) + "-" + c.move(1) + "[-]]")
		
		bf.WriteString(c.move(3) + "[")
		
		tks := blocks[id]
		jumped := false
		for i := 0; i < len(tks); i++ {
			switch tks[i].Type {
			case "PRINT":
				if i+1 < len(tks) {
					if tks[i+1].Type == "STR" {
						s := strings.ReplaceAll(tks[i+1].Value, "\\n", string(rune(10)))
						for _, char := range s {
							bf.WriteString(c.move(1) + "[-]" + strings.Repeat("+", int(char)) + "." + c.move(0))
						}
					} else {
						bf.WriteString(c.move(c.getAddr(tks[i+1].Value)) + "." + c.move(0))
					}
					i++
				}
			case "INPUT":
				if i+1 < len(tks) {
					bf.WriteString(c.move(c.getAddr(tks[i+1].Value)) + "," + c.move(0))
					i++
				}
			case "VAR":
				varName := tks[i].Value
				isIncrement := false
				for j := i + 1; j < len(tks); j++ {
					if tks[j].Type == "PLUS" {
						isIncrement = true
						break
					}
				}

				if isIncrement {
					fmt.Fprintf(os.Stderr, "  -> MATCHED: %s = %s + 1\n", varName, varName)
					bf.WriteString(c.move(c.getAddr(varName)) + "+" + c.move(0))
				}
				
				for i+1 < len(tks) && tks[i+1].Type != "PRINT" && tks[i+1].Type != "INPUT" && tks[i+1].Type != "GOTO" {
					i++
				}
			case "GOTO":
				if i+1 < len(tks) {
					target := lineMap[tks[i+1].Value]
					bf.WriteString(c.move(0) + "[-]" + strings.Repeat("+", target))
					jumped = true
					i++
				}
			}
		}

		if !jumped {
			bf.WriteString(c.move(0) + "+")
		}
		bf.WriteString(c.move(3) + "[-]]")
		bf.WriteString(c.move(0))
	}

	bf.WriteString("]") 
	fmt.Println(bf.String())
}
