package eu.wohlben.qits.cli.access.deployments;

import picocli.CommandLine;

/**
 * {@code qits deployments}: the deployer's doors. {@code settings} (epic qits-765) and {@code
 * database} (qits-2175), {@code requests} (qits-2268), {@code rollback} (qits-2779), {@code redeploy} (qits-3185),
 * {@code retire} (qits-3261), {@code decommission} and {@code decommissions} (qits-3529), {@code
 * resolver-drift} (qits-3256), {@code resolver-drift align} (qits-3508), {@code applications} and {@code
 * list} (qits-3659).
 */
@CommandLine.Command(name = "deployments", mixinStandardHelpOptions = true,
        subcommands = {SettingsCommand.class, DatabaseCommand.class, RequestsCommand.class,
                RollbackCommand.class, RedeployCommand.class, RetireCommand.class,
                DecommissionCommand.class, DecommissionsCommand.class, ResolverDriftCommand.class,
                ApplicationsCommand.class, DeploymentsListCommand.class},
        description = "The deployer, qits-deployments. `settings` reads and writes the values it hands each "
                + "application in each environment. `database` moves an application's database to another server or name, "
                + "and lists every move. `requests` approves a deployment request held for a person's approval. `rollback` puts one "
                + "application back on a version that served before. `redeploy` deploys one application again at "
                + "the version it is serving, so changed settings reach it. `retire` removes one application that "
                + "nothing replaces. `decommission` then deletes the packages it published, for good; "
                + "`decommissions` lists those runs. `resolver-drift` shows which private "
                + "services resolve through other DNS servers than a deployment would hand them now; "
                + "`resolver-drift align` moves the ones a rolling update can move. `applications` lists every "
                + "application in every environment, and `list` one environment's deployments.")
public class DeploymentsCommand implements Runnable {

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }
}
