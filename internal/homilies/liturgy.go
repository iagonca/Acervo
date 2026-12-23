package homilies

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// weekDays é a ordem da semana litúrgica, com os códigos usados nos títulos.
var weekDays = []string{"Dom", "2af", "3af", "4af", "5af", "6af", "Sab"}

var readableDays = map[string]string{
	"Dom": "domingo", "2af": "segunda-feira", "3af": "terça-feira",
	"4af": "quarta-feira", "5af": "quinta-feira", "6af": "sexta-feira",
	"Sab": "sábado",
}

var spelledOutDays = map[string]string{
	"domingo": "Dom", "segundafeira": "2af", "tercafeira": "3af",
	"quartafeira": "4af", "quintafeira": "5af", "sextafeira": "6af",
	"sabado": "Sab",
}

// A playlist mudou de formato por volta do vídeo 1500, e os dois valem:
//
//	antigo: "13ª STC – Terça-feira - 01/07 – ABANDONO EM DEUS: ..."
//	atual:  "Homilia 3af 13 STC - ABANDONO EM DEUS: ..."
//
// STC = Tempo Comum, SP = Páscoa, SA = Advento, SQ = Quaresma.
var (
	currentTitlePattern = regexp.MustCompile(`(?i)(Dom|Sab|[2-6]af)[\s\p{Z}]+(\d{1,2})[\s\p{Z}]+(STC|SP|SA|SQ)`)
	oldTitlePattern     = regexp.MustCompile(`(?i)(\d{1,2})[\s\p{Z}]*ª?[\s\p{Z}]*(STC|SP|SA|SQ)[\s\p{Z}]*[–—-][\s\p{Z}]*([^\s\p{Z}]+)`)
)

// liturgicalDay é o dia litúrgico escondido no título de uma homilia.
type liturgicalDay struct {
	Season string
	Week   int
	Day    string
}

func (d liturgicalDay) readable() string {
	return fmt.Sprintf("%s da %dª semana (%s)", readableDays[d.Day], d.Week, d.Season)
}

// parseLiturgicalDay devolve false para um título que não segue nenhum dos
// formatos: o detector de lacunas ignora esses casos em vez de inventar.
func parseLiturgicalDay(title string) (liturgicalDay, bool) {
	if match := findWholeWords(currentTitlePattern, title); match != nil {
		day := strings.ToUpper(match[1][:1]) + strings.ToLower(match[1][1:])
		return newLiturgicalDay(match[3], match[2], day), true
	}
	if match := oldTitlePattern.FindStringSubmatch(title); match != nil {
		key := strings.ReplaceAll(strings.ToLower(stripAccents(match[3])), "-", "")
		if day, known := spelledOutDays[key]; known {
			return newLiturgicalDay(match[2], match[1], day), true
		}
	}
	return liturgicalDay{}, false
}

func newLiturgicalDay(season, week, day string) liturgicalDay {
	value, _ := strconv.Atoi(week) // os padrões só aceitam algarismos
	return liturgicalDay{Season: strings.ToUpper(season), Week: value, Day: day}
}

// findWholeWords é a primeira ocorrência que não começa nem termina no meio
// de uma palavra. O \b do Go só conhece letras sem acento.
func findWholeWords(pattern *regexp.Regexp, text string) []string {
	for start := 0; start < len(text); {
		position := pattern.FindStringSubmatchIndex(text[start:])
		if position == nil {
			return nil
		}
		begin, end := start+position[0], start+position[1]
		before, _ := utf8.DecodeLastRuneInString(text[:begin])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !isWordRune(before) && !isWordRune(after) {
			return pattern.FindStringSubmatch(text[begin:end])
		}
		_, size := utf8.DecodeRuneInString(text[begin:])
		start = begin + size
	}
	return nil
}

func isWordRune(r rune) bool {
	return r != utf8.RuneError && (r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r))
}

var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "ê", "e", "è", "e",
	"í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c",
	"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A", "É", "E", "Ê", "E", "È", "E",
	"Í", "I", "Ó", "O", "Ô", "O", "Õ", "O", "Ú", "U", "Ü", "U", "Ç", "C",
)

// stripAccents cobre os acentos do português, tanto na letra pronta quanto na
// letra seguida do acento separado, que é como o macOS grava alguns nomes.
func stripAccents(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, accents.Replace(text))
}

// gap é um dia litúrgico ausente na sequência.
type gap struct {
	Day liturgicalDay
	// After é o último arquivo antes do buraco.
	After Number
}

func (g gap) readable() string { return fmt.Sprintf("%s, após o nº %s", g.Day.readable(), g.After) }

// findGaps acha os dias que faltam entre o primeiro e o último dia presentes
// de cada semana. Sem esse recorte, a semana em andamento apareceria como
// seis lacunas toda segunda-feira.
func findGaps(items folder) []gap {
	type week struct {
		season string
		number int
	}
	weeks := map[week]map[int]Number{}
	for _, item := range items {
		day, ok := parseLiturgicalDay(item.Title)
		if !ok {
			continue
		}
		key := week{day.Season, day.Week}
		if weeks[key] == nil {
			weeks[key] = map[int]Number{}
		}
		weeks[key][slices.Index(weekDays, day.Day)] = item.Number
	}
	keys := slices.SortedFunc(maps.Keys(weeks), func(a, b week) int {
		return cmp.Or(cmp.Compare(a.season, b.season), cmp.Compare(a.number, b.number))
	})

	var found []gap
	for _, key := range keys {
		present := weeks[key]
		first, last := len(weekDays), -1
		for index := range present {
			first, last = min(first, index), max(last, index)
		}
		var previous Number
		for index := first; index <= last; index++ {
			if number, ok := present[index]; ok {
				if number.Compare(previous) > 0 {
					previous = number
				}
				continue
			}
			found = append(found, gap{
				Day:   liturgicalDay{Season: key.season, Week: key.number, Day: weekDays[index]},
				After: previous,
			})
		}
	}
	return found
}
