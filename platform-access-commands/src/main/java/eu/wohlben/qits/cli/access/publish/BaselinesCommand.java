package eu.wohlben.qits.cli.access.publish;

import picocli.CommandLine;

/**
 * {@code qits artifacts baselines} (qits-3013): regenerated test baselines (screenshots, frozen
 * pages) kept in qits-artifacts' blob store instead of git, with one small reference file per
 * baseline committed in a mirrored tree. {@code push} is a CI step's; {@code pull} anybody's.
 * In this package because it speaks the publish client's wire ({@link Http}, {@link Store}).
 */
@CommandLine.Command(name = "baselines", mixinStandardHelpOptions = true,
        subcommands = {BaselinesPushCommand.class, BaselinesPullCommand.class},
        description = {"Test baselines kept in the artifacts store instead of git: screenshots and frozen pages a "
                + "test run compares against. git keeps one reference per baseline, <refs>/<path>.ref, in a tree "
                + "of its own that mirrors the baselines' paths (by default .baselines/), holding the file's "
                + "sha-256 and size; the bytes live in the store's ci-baselines repository.",
                "push (a CI step) uploads what the store lacks and writes the references; pull puts the files "
                        + "the references name in place."},
        footerHeading = "%nNotes:%n",
        footer = {
                "- A reference is exactly one line: sha256:<64 lowercase hex> <size in bytes>.",
                "- --include is a glob relative to --root, with / between directories, read as Java's glob: * and ? "
                        + "stay inside one directory, ** crosses directories, {a,b} is either. **/x/** needs at "
                        + "least one directory before x, so it does not match x/ at the root itself.",
                "- The store is https://registry.qits.$QITS_DOMAIN; without QITS_DOMAIN both commands refuse."})
public class BaselinesCommand implements Runnable {

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }
}
