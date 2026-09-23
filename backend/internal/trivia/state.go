package trivia

type RunState struct {
	Strikes, Solved, CurrentStreak, LongestStreak, DifficultyLevel int32
	Completed                                                      bool
}

func ApplyOutcome(state RunState, correct bool, sentenceIndex int32) RunState {
	if state.Completed {
		return state
	}
	if correct {
		state.Solved++
		state.CurrentStreak++
		if state.CurrentStreak > state.LongestStreak {
			state.LongestStreak = state.CurrentStreak
		}
		if sentenceIndex <= 2 {
			state.DifficultyLevel += 2
		} else {
			state.DifficultyLevel++
		}
		return state
	}
	state.Strikes++
	state.CurrentStreak = 0
	if state.DifficultyLevel > 0 {
		state.DifficultyLevel--
	}
	state.Completed = state.Strikes >= 3
	return state
}
