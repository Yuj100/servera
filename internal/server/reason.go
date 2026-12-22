package server

import "regexp"

// What a machine answered, and what that means to a person. The first that fits is taken.
var plainReasons = []struct {
	is   *regexp.Regexp
	says string
}{
	{regexp.MustCompile(`(?i)out of memory|(code|status) 137\b`), "It ran out of memory."},
	{regexp.MustCompile(`(?i)no space left|disk (is )?full`), "The disk is full."},
	{regexp.MustCompile(`(?i)\b(node|server) (is )?(offline|not connected)|agent disconnected`), "Its server does not answer."},
	{regexp.MustCompile(`(?i)no (other )?(schedulable |online )?(node|server) (is )?online`), "No server is online for it."},
	{regexp.MustCompile(`(?i)pre-deploy command`), "Its pre-deploy command failed."},
	{regexp.MustCompile(`(?i)health ?check|health command|become healthy`), "Its health check did not pass."},
	{regexp.MustCompile(`(?i)no such (container|service)|is not running`), "It was not running."},
	{regexp.MustCompile(`(?i)i/o timeout|deadline exceeded|timed out`), "It took too long."},
	{regexp.MustCompile(`(?i)password authentication failed|access denied for user`), "Its password was not accepted."},
	{regexp.MustCompile(`(?i)backup.*(damaged|checksum)|its checksum does not match`), "The backup's file is damaged."},
	{regexp.MustCompile(`(?i)backup.*(no such file|not on this server)`), "The backup's file is not there."},
	{regexp.MustCompile(`(?i)^((the )?container )?(exited|stopped)\b`), "It stopped by itself."},
}

// machineTalk is an answer meant for a log: what wraps another error, a path, a code, a command.
var machineTalk = regexp.MustCompile(`: |(^|\s)/\w|\bcode \d|\bdaemon\b|\bnode\b|0x|[{}<>=]`)

// plainReason is why something failed, for a row that leads to the whole of it: one sentence, or
// nothing when all there is was written for a log.
func plainReason(text string) string {
	for _, r := range plainReasons {
		if r.is.MatchString(text) {
			return r.says
		}
	}
	first := firstSentence(text)
	if machineTalk.MatchString(first) {
		return ""
	}
	return asSentence(first)
}
