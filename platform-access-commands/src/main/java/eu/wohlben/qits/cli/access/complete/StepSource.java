package eu.wohlben.qits.cli.access.complete;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import jakarta.enterprise.context.ApplicationScoped;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;

/**
 * The release steps of the chosen project (qits-3953): every live one and the newest ended ones, in
 * the order the platform runs them, as `qits release-request steps` lists them.
 * <p>
 * The label carries what a person picks by — the queue, the request, the step and its state — while
 * the value is the bare id the commands take. Typing in the list matches the label, so "failed"
 * finds the red ones.
 */
@ApplicationScoped
public class StepSource extends PlatformSource {

    /** A screenful and a scroll of ended steps. Older ones are found by id. */
    static final int RECENT = 30;

    @Override
    public Set<String> dependsOn() {
        return Set.of("project");
    }

    @Override
    public List<Choice> choices(Map<String, String> chosen) {
        ProjectsApi api = projects();
        JsonNode project = read(() -> api.project(chosen.get("project").strip()));
        List<Choice> choices = new ArrayList<>();
        read(() -> api.release().projectSteps(ProjectsApi.text(project, "id"), null, null, null, RECENT))
                .path("steps").forEach(step -> {
                    String id = ProjectsApi.text(step, "id");
                    JsonNode queue = step.path("queue");
                    String group = ProjectsApi.text(queue, "group").toUpperCase(Locale.ROOT);
                    String place = "NEXT".equals(group) && queue.path("position").isNumber()
                            ? "NEXT #" + queue.path("position").asInt() : group;
                    choices.add(new Choice(id, columns(id, place + "  " + ProjectsApi.text(step, "requestQualifiedId")
                            + "  " + ProjectsApi.text(step, "phase") + "/" + ProjectsApi.text(step, "step") + "  "
                            + ProjectsApi.text(step, "state"))));
                });
        return choices;
    }
}
