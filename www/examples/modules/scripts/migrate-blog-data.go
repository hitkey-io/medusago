package scripts

import (
	"context"
	"fmt"
	"log/slog"

	typescommon "github.com/hitkey-io/medusago/packages/core/types/src/common"
	"github.com/hitkey-io/medusago/packages/core/utils/src/common"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
	utilsmodulessdk "github.com/hitkey-io/medusago/packages/core/utils/src/modules-sdk"
	"github.com/hitkey-io/medusago/www/examples/modules/blog"
)

// region: migration-script
// MigrateBlogData sets the publication date of the published posts that
// have none. db:migrate runs it once.
func MigrateBlogData(ctx context.Context, args typescommon.ExecArgs) error {
	logger := args.Container.Resolve(common.ContainerRegistrationKeys.LOGGER).(*slog.Logger)

	// Do nothing if the Blog Module isn't registered.
	blogService, ok := args.Container.Resolve(blog.Name).(*blog.BlogModuleService)
	if !ok {
		return nil
	}

	posts := blogService.Internal("Post")
	published, err := posts.List(ctx, rec("status", "published", "published_at", nil), utilsmodulessdk.FindConfig{Select: []string{"id"}})
	if err != nil {
		return err
	}
	now := dal.FormatJSDate(dal.Now())
	for _, post := range published {
		id, _ := post.Get("id")
		if _, err := posts.Update(ctx, rec("id", id, "published_at", now)); err != nil {
			return err
		}
	}
	logger.Info(fmt.Sprintf("Set the publication date of %d posts", len(published)))
	return nil
}

// endregion: migration-script
