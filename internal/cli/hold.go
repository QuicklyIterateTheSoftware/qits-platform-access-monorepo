package cli

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// notHeld is the error of a `deployments retire --keep-database` whose answer says nothing of databases.
// A qits-deployments from before qits-5690 skips the flag without a word, and deletes them 7 days later.
func notHeld(line *command.Line, answer any) error {
	if line.Node.Command.OperationID != "retireApplication" || line.Values["body.keepDatabase"] != true {
		return nil
	}
	if notice, _ := at(answer, "databaseNotice").(string); notice != "" {
		return nil
	}
	return failure.Failedf("The databases are NOT held: this qits-deployments does not know --keep-database. The application is being retired, " +
		"and its databases are deleted for good 7 days after that. Within that time deploy a newer qits-deployments and call this again, " +
		"or name the databases in the setting QITS_DEPLOYMENTS_DATABASE_DROP_HOLD of qits-deployments and redeploy it.")
}
