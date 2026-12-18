package deliver

import (
	"errors"
	"fmt"

	"github.com/intentd/waas/internal/build"
	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/dashboard"
	dl "github.com/intentd/waas/internal/deliver"
)

// failure reports err, a failed what, to c's summary, with the error lines
// of a failed command's output, and returns it.
func failure(c ci.Context, what string, err error, links []dashboard.Link) error {
	summary := fmt.Sprintf("## ❌ %s failed\n\n", what)
	var failed *build.Failed
	if errors.As(err, &failed) {
		summary += fmt.Sprintf("`%s` exited %d:\n\n```\n%s\n```\n", failed.Command, failed.Code, build.Excerpt(failed.Output))
	} else {
		summary += "```\n" + err.Error() + "\n```\n"
	}
	summary += dl.Links(links)
	if serr := c.Summary(summary); serr != nil {
		return errors.Join(err, serr)
	}
	return err
}
