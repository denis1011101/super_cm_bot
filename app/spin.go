package app

import (
	"log"
	"math/rand"
	"time"
)

type Pen struct {
	Size           int
	LastUpdateTime time.Time
}

type SpinpenResult struct {
	ResultType string
	Size       int
}

const (
	maxRoll    = 10_000_000
	resetRange = 100_000
	swapRange  = resetRange * 9 / 10
)

func SpinPenSize(pen Pen) SpinpenResult {
	return spinWithRoll(pen, rollForPen(pen), false)
}

func SpinAddPenSize(_ Pen) SpinpenResult {
	return calculateResult(true, false)
}

func SpinDiffPenSize(pen Pen) SpinpenResult {
	return spinWithRoll(pen, rollForPen(pen), true)
}

func rollForPen(pen Pen) int {
	if pen.Size >= 1000 {
		return maxRoll
	}
	lower := pen.Size * 10_000
	return lower + rand.Intn(maxRoll-lower+1)
}

// Один бросок сохраняет прежний шанс обнуления. Обмен доступен только в /pen.
func spinWithRoll(pen Pen, roll int, diffOnly bool) SpinpenResult {
	switch {
	case roll > maxRoll-resetRange:
		return SpinpenResult{ResultType: "RESET", Size: -pen.Size}
	case !diffOnly && roll > maxRoll-resetRange-swapRange:
		return SpinpenResult{ResultType: "SWAP"}
	default:
		return calculateResult(false, diffOnly)
	}
}

// SpinRegularPenSize используется, когда в чате не с кем меняться.
func SpinRegularPenSize() SpinpenResult {
	return calculateResult(false, false)
}

func calculateResult(needAdd bool, needDiff bool) SpinpenResult {
	min := -10000000
	if needAdd {
		min = 0
	}
	max := 50000000
	if needDiff {
		max = 0
	}

	randomInt := rand.Intn(max-min+1) + min
	log.Printf("Random integer generated: %d", randomInt)

	if randomInt > 40000000 {
		randomInt -= 40000000
	}
	if randomInt > 30000000 {
		randomInt -= 30000000
	}
	if randomInt > 20000000 {
		randomInt -= 20000000
	}
	if randomInt > 10000000 {
		randomInt -= 10000000
	}

	multiplicator := 1
	if randomInt < 0 {
		multiplicator = -1
	}

	size := calculateRandSize(randomInt * multiplicator)
	log.Printf("Calculated size: %d", size)

	if size > 0 {
		size *= multiplicator
	}

	switch {
	case size < 0:
		log.Printf("Result type: DIFF, size: %d", size)
		return SpinpenResult{ResultType: "DIFF", Size: size}
	case size == 0:
		log.Printf("Result type: ZERO, size: %d", size)
		return SpinpenResult{ResultType: "ZERO", Size: size}
	default:
		log.Printf("Result type: ADD, size: %d", size)
		return SpinpenResult{ResultType: "ADD", Size: size}
	}
}

func calculateRandSize(randomInt int) int {
	log.Printf("calculateRandSize called with randomInt: %d", randomInt)
	var size int
	switch {
	case randomInt > 500000 && randomInt <= 4000000:
		size = 1
	case randomInt > 4000000 && randomInt <= 6500000:
		size = 2
	case randomInt > 6500000 && randomInt <= 8000000:
		size = 3
	case randomInt > 8000000 && randomInt <= 9500000:
		size = 4
	case randomInt > 9500000 && randomInt <= 10000000:
		size = 5
	default:
		size = 0
	}
	log.Printf("Calculated size: %d", size)
	return size
}

type Member struct {
	ID   int64
	Name string
}

type SpinAction struct{}

type SpinMemberResult struct {
	ResultType   string
	AnotherField int
}

// Выбирает случайного участника из списка
func SelectRandomMember(members []Member) Member {
	if len(members) == 0 {
		return Member{}
	}
	randomInt := rand.Intn((len(members) * 1000000) - 1)
	selectedMember := members[randomInt/1000000]
	log.Printf("Selected member: %+v", selectedMember)
	return selectedMember
}

// Возвращает true, если действие должно быть пропущено (1% шанс)
func SpinSkipAction() bool {
	randomInt := rand.Intn(100)
	return randomInt > 98
}
