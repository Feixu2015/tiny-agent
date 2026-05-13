package agent

import "tiny-agent/pkg/api"

func estimateTokens(msgs []api.Message) int {
	total := 0
	for _, m := range msgs {
		total += len(m.Content) / 4
		for _, tc := range m.ToolCalls {
			total += len(tc.Function.Arguments) / 4
			total += len(tc.Function.Name) / 4
		}
	}
	total += len(msgs) * 4
	return total
}
