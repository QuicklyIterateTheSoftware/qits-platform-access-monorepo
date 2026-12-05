package eu.wohlben.qits.cli.access.publish;

import java.util.function.Supplier;

/** The platform's Go module paths: {@code qits.$QITS_DOMAIN/} followed by a name that never holds the domain. */
final class GoModules {

    private GoModules() {
    }

    /**
     * {@code qits.<domain>/<name>}. Refuses a name that already holds the prefix, or starts or ends
     * with {@code /}: the platform's domain is never written into a declaration.
     */
    static String path(String name, Supplier<String> domain) {
        String prefix = "qits." + domain.get();
        if (name.equals(prefix) || name.startsWith(prefix + "/") || name.startsWith("/") || name.endsWith("/")) {
            throw CliException.policy("--name '" + name + "' must be the module path below " + prefix
                    + "/, without the domain: for " + prefix + "/qits-integrations-golib it is "
                    + "qits-integrations-golib");
        }
        return prefix + "/" + name;
    }
}
