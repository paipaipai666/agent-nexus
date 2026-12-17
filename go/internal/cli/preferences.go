package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"agentnexus/internal/memory"
	"agentnexus/internal/store"
)

func newPreferencesCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "preferences", Short: "管理自动提供给模型的个人和工作区偏好"}
	for _, spec := range []struct {
		use  string
		args cobra.PositionalArgs
	}{{"list", cobra.NoArgs}, {"set user|workspace KEY BODY [REVISION]", cobra.RangeArgs(3, 4)}, {"remove user|workspace KEY REVISION", cobra.ExactArgs(3)}} {
		cmd.AddCommand(&cobra.Command{Use: spec.use, Args: spec.args, RunE: func(c *cobra.Command, args []string) error {
			_, db, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			workspace, err := store.NormalizeWorkspace(".")
			if err != nil {
				return err
			}
			p := memory.NewPreferences(db.DB, db.Reader(), workspace)
			if c.Name() == "list" {
				rows, err := p.List(c.Context())
				if err != nil {
					return err
				}
				for _, v := range rows {
					fmt.Println(v.Scope, v.Key, v.Revision, v.Body)
				}
				return nil
			}
			v := memory.Preference{Scope: args[0], Key: args[1]}
			if c.Name() == "remove" {
				v.Revision = args[2]
				return p.Remove(v)
			}
			v.Body = args[2]
			if len(args) > 3 {
				v.Revision = args[3]
			}
			v, err = p.Set(v)
			if err == nil {
				fmt.Println(v.Scope, v.Key, v.Revision, v.Body)
			}
			return err
		}})
	}
	return cmd
}
