package patterns

import (
	"regexp"
	"strings"
)

// phpClass is a class, interface, trait or enum of the project's own code, as far as the patterns need it.
type phpClass struct {
	Name      string
	FQN       string
	Namespace string
	File      string
	// Kind is "class", "interface", "trait" or "enum".
	Kind     string
	Abstract bool
	Readonly bool
	// Extends is the parent class (an interface: its parents), Implements the interfaces, both fully qualified.
	Extends    []string
	Implements []string
	// Attributes are those on the declaration, BodyAttributes those inside it (on methods, properties), qualified.
	Attributes     []string
	BodyAttributes []string
	Methods        []phpMethod
	// ConstructorTypes are the types of the constructor's parameters, qualified.
	ConstructorTypes []string
	// Imports are the file's use statements, qualified.
	Imports []string
	// ReturnsThis counts "return $this;".
	ReturnsThis int
	Body        string
}

type phpMethod struct {
	Name     string
	Static   bool
	Abstract bool
	// Return is the declared return type as written ("static", "?self", "Foo"), empty without one.
	Return string
	// Parameters are the parameters' types, qualified.
	Parameters []string
}

var (
	namespacePattern   = regexp.MustCompile(`\bnamespace\s+([A-Za-z_][\w\\]*)\s*[;{]`)
	importPattern      = regexp.MustCompile(`(?m)(?:^|[;{}])\s*use\s+\\?([A-Za-z_][\w\\]*)(?:\s+as\s+(\w+))?\s*;`)
	declarationPattern = regexp.MustCompile(`\b((?:(?:abstract|final|readonly)\s+)*)(class|interface|trait|enum)\s+([A-Za-z_]\w*)`)
	attributePattern   = regexp.MustCompile(`#\[\s*\\?([A-Za-z_][\w\\]*)`)
	methodPattern      = regexp.MustCompile(`((?:(?:abstract|final|static|public|protected|private)\s+)*)function\s+&?([A-Za-z_]\w*)\s*\(`)
	returnThisPattern  = regexp.MustCompile(`return\s+\$this\s*;`)
	returnTypePattern  = regexp.MustCompile(`^\s*:\s*([?\\\w|&]+)`)
	keywords           = map[string]bool{"extends": true, "implements": true}
	parameterWords     = map[string]bool{"public": true, "protected": true, "private": true, "readonly": true}
	builtinTypes       = map[string]bool{
		"string": true, "int": true, "float": true, "bool": true, "array": true, "iterable": true, "callable": true,
		"object": true, "mixed": true, "void": true, "null": true, "false": true, "true": true, "never": true,
		"self": true, "static": true, "parent": true,
	}
)

// parseFile reads the declarations of one PHP file.
func parseFile(source, file string) []phpClass {
	code := stripped(source)
	namespace := ""

	if match := namespacePattern.FindStringSubmatch(code); match != nil {
		namespace = match[1]
	}

	imports := map[string]string{}
	var imported []string

	// The imports stand before the declarations (a "use" inside a class takes a trait).
	header := code

	if location := declarationPattern.FindStringIndex(code); location != nil {
		header = code[:location[0]]
	}

	for _, match := range importPattern.FindAllStringSubmatch(header, -1) {
		if strings.HasPrefix(match[1], "function ") || strings.HasPrefix(match[1], "const ") {
			continue
		}

		alias := match[2]

		if alias == "" {
			alias = lastPart(match[1])
		}

		imports[strings.ToLower(alias)] = match[1]
		imported = append(imported, match[1])
	}

	resolve := func(name string) string {
		return qualified(name, namespace, imports)
	}

	var classes []phpClass
	start := 0

	for _, location := range declarationPattern.FindAllStringSubmatchIndex(code, -1) {
		if location[0] < start {
			continue
		}

		// Not "Foo::class", "$x->class" or "new class …".
		before := strings.TrimRight(code[:location[0]], " \t\r\n")

		if strings.HasSuffix(before, "::") || strings.HasSuffix(before, "->") || strings.HasSuffix(before, "new") {
			continue
		}

		modifiers, kind, name := code[location[2]:location[3]], code[location[4]:location[5]], code[location[6]:location[7]]

		if keywords[name] {
			continue
		}

		open := strings.IndexByte(code[location[1]:], '{')

		if open < 0 {
			continue
		}

		header := code[location[7] : location[1]+open]
		bodyStart := location[1] + open
		bodyEnd := matching(code, bodyStart)
		body := code[bodyStart:bodyEnd]
		class := phpClass{
			Name: name, FQN: joinName(namespace, name), Namespace: namespace, File: file, Kind: kind,
			Abstract: strings.Contains(modifiers, "abstract"), Readonly: strings.Contains(modifiers, "readonly"),
			Imports: imported, ReturnsThis: len(returnThisPattern.FindAllStringIndex(body, -1)), Body: body,
		}

		class.Extends, class.Implements = heritage(header, resolve)

		for _, attribute := range attributePattern.FindAllStringSubmatch(leadingPart(code[:location[0]]), -1) {
			class.Attributes = append(class.Attributes, resolve(attribute[1]))
		}

		for _, attribute := range attributePattern.FindAllStringSubmatch(body, -1) {
			class.BodyAttributes = append(class.BodyAttributes, resolve(attribute[1]))
		}

		class.Methods = methods(body, resolve)

		for _, method := range class.Methods {
			if method.Name == "__construct" {
				class.ConstructorTypes = method.Parameters
			}
		}

		classes = append(classes, class)
		start = bodyEnd
	}

	return classes
}

// heritage reads "extends A implements B, C" (an interface: "extends A, B").
func heritage(header string, resolve func(string) string) (extends, implements []string) {
	header = strings.TrimSpace(header)
	extendsPart, implementsPart := "", ""

	if index := strings.Index(header, "implements"); index >= 0 {
		implementsPart = header[index+len("implements"):]
		header = header[:index]
	}

	if index := strings.Index(header, "extends"); index >= 0 {
		extendsPart = header[index+len("extends"):]
	}

	names := func(list string) []string {
		var result []string

		for _, part := range strings.Split(list, ",") {
			if part = strings.TrimSpace(part); part != "" {
				result = append(result, resolve(part))
			}
		}

		return result
	}

	return names(extendsPart), names(implementsPart)
}

// methods reads the methods of a class body with their parameters' and return types.
func methods(body string, resolve func(string) string) []phpMethod {
	var result []phpMethod

	for _, location := range methodPattern.FindAllStringSubmatchIndex(body, -1) {
		modifiers := body[location[2]:location[3]]
		method := phpMethod{Name: body[location[4]:location[5]], Static: strings.Contains(modifiers, "static"), Abstract: strings.Contains(modifiers, "abstract")}
		open := location[1] - 1
		closing := matchingParenthesis(body, open)
		method.Parameters = parameterTypes(body[open+1:closing], resolve)

		if closing+1 < len(body) {
			if match := returnTypePattern.FindStringSubmatch(body[closing+1:]); match != nil {
				method.Return = match[1]
			}
		}

		result = append(result, method)
	}

	return result
}

// parameterTypes are the declared class types of a parameter list (builtin types left out).
func parameterTypes(list string, resolve func(string) string) []string {
	var types []string

	for _, parameter := range splitTopLevel(list) {
		// Attributes on parameters are no types.
		parameter = attributePattern.ReplaceAllString(parameter, "")

		for _, word := range strings.Fields(parameter) {
			if strings.HasPrefix(word, "$") || strings.HasPrefix(word, "...") || strings.HasPrefix(word, "&") || word == "=" {
				break
			}

			if parameterWords[strings.ToLower(word)] {
				continue
			}

			for _, typeName := range strings.FieldsFunc(word, func(r rune) bool { return r == '|' || r == '&' || r == '?' || r == '(' || r == ')' }) {
				if !builtinTypes[strings.ToLower(typeName)] && typeName != "]" {
					types = append(types, resolve(typeName))
				}
			}
		}
	}

	return types
}

// splitTopLevel splits at commas outside brackets.
func splitTopLevel(list string) []string {
	var parts []string
	depth, from := 0, 0

	for index, character := range list {
		switch character {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, list[from:index])
				from = index + 1
			}
		}
	}

	return append(parts, list[from:])
}

// leadingPart is what stands right before a declaration: from the last statement's or block's end.
func leadingPart(before string) string {
	end := strings.LastIndexAny(before, ";}")

	return before[end+1:]
}

// matching is the index after the brace that closes the one at open (the code's end when unbalanced).
func matching(code string, open int) int {
	depth := 0

	for index := open; index < len(code); index++ {
		switch code[index] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return index + 1
			}
		}
	}

	return len(code)
}

// matchingParenthesis is the index of the parenthesis that closes the one at open.
func matchingParenthesis(code string, open int) int {
	depth := 0

	for index := open; index < len(code); index++ {
		switch code[index] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return index
			}
		}
	}

	return len(code) - 1
}

// qualified is a name as PHP resolves it in the namespace with the imports.
func qualified(name, namespace string, imports map[string]string) string {
	name = strings.TrimSpace(name)

	if strings.HasPrefix(name, "\\") {
		return strings.TrimPrefix(name, "\\")
	}

	first, rest, nested := strings.Cut(name, "\\")

	if full, ok := imports[strings.ToLower(first)]; ok {
		if nested {
			return full + "\\" + rest
		}

		return full
	}

	return joinName(namespace, name)
}

func joinName(namespace, name string) string {
	if namespace == "" {
		return name
	}

	return namespace + "\\" + name
}

func lastPart(name string) string {
	return name[strings.LastIndex(name, "\\")+1:]
}

// stripped is the code with comments and the contents of strings blanked out (line breaks kept), so that what is
// left is declarations and statements; attributes (#[…]) stay.
func stripped(source string) string {
	var out strings.Builder
	out.Grow(len(source))
	blank := func(character byte) {
		if character == '\n' {
			out.WriteByte('\n')
		} else {
			out.WriteByte(' ')
		}
	}

	for index := 0; index < len(source); index++ {
		character := source[index]
		next := byte(0)

		if index+1 < len(source) {
			next = source[index+1]
		}

		switch {
		case character == '/' && next == '/', character == '#' && next != '[':
			for index < len(source) && source[index] != '\n' {
				blank(source[index])
				index++
			}

			if index < len(source) {
				out.WriteByte('\n')
			}
		case character == '/' && next == '*':
			end := strings.Index(source[index+2:], "*/")
			stop := len(source)

			if end >= 0 {
				stop = index + 2 + end + 2
			}

			for ; index < stop; index++ {
				blank(source[index])
			}

			index--
		case character == '\'' || character == '"':
			out.WriteByte(character)
			index++

			for index < len(source) && source[index] != character {
				if source[index] == '\\' && index+1 < len(source) {
					blank(source[index])
					index++
				}

				blank(source[index])
				index++
			}

			if index < len(source) {
				out.WriteByte(character)
			}
		case character == '<' && strings.HasPrefix(source[index:], "<<<"):
			index = heredoc(source, index, blank, &out)
		default:
			out.WriteByte(character)
		}
	}

	return out.String()
}

var heredocStart = regexp.MustCompile(`^<<<[ \t]*['"]?([A-Za-z_]\w*)['"]?\r?\n`)

// heredoc blanks a heredoc or nowdoc starting at index and returns the index of its last character.
func heredoc(source string, index int, blank func(byte), out *strings.Builder) int {
	match := heredocStart.FindStringSubmatch(source[index:])

	if match == nil {
		out.WriteString("<<<")

		return index + 2
	}

	closing := regexp.MustCompile(`(?m)^[ \t]*` + match[1] + `\b`)
	from := index + len(match[0])
	end := closing.FindStringIndex(source[from:])
	stop := len(source)

	if end != nil {
		stop = from + end[1]
	}

	out.WriteString("''")

	for position := index + 2; position < stop; position++ {
		blank(source[position])
	}

	return stop - 1
}
