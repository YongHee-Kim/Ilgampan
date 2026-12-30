import type { Attachment, IssueDetail } from "../src/lib/types.ts";
import { makeMidi, makePng, makeWav } from "./media.ts";
import { MockStore, type NewFile } from "./store.ts";

// Made once and shared by every review that uses them.
const wavs = {
  before: makeWav("before"),
  new: makeWav("new"),
  "real piano": makeWav("real piano"),
};
const pngs = { before: makePng("before"), after: makePng("after") };

export const strikes = (set = "strikes C4"): NewFile[] => [
  { filename: "c4_before.wav", data: wavs.before, set, version: "before" },
  { filename: "c4_new.wav", data: wavs.new, set, version: "new" },
  { filename: "c4_real_piano.wav", data: wavs["real piano"], set, version: "real piano" },
];

export const landscape = (set = "evening light"): NewFile[] => [
  { filename: "landscape_before.png", data: pngs.before, set, version: "before" },
  { filename: "landscape_after.png", data: pngs.after, set, version: "after" },
];

/**
 * Two projects and nine issues that cover every status, assignee and kind of event. Built with the normal rules.
 * Both projects have a #1, so a page that mixes up numbers and ids shows it.
 */
export function seededStore(): MockStore {
  const store = new MockStore();
  const at = (hoursAgo: number) => {
    const time = Date.now() - hoursAgo * 3_600_000;
    store.now = () => new Date(time);
  };
  const versionId = (issue: IssueDetail, version: string) =>
    issue.attachments.find((a: Attachment) => a.version === version)!.id;

  at(400);
  const piano = store.createProject({ slug: "piano-synth", name: "Piano synth", repo_tag: "piano-synth" }).id;
  const shaders = store.createProject({ slug: "shader-lab", name: "Shader lab" }).id;
  // Beside the ten that every project starts with.
  const addLabels = (project: number, labels: [name: string, colour: string, description?: string][]) => {
    for (const [name, colour, description] of labels) store.createLabel(project, { name, colour, description });
  };
  addLabels(piano, [
    ["audio", "#1d76db", "Anything that can be heard"],
    ["bass", "#5319e7"],
    ["dsp", "#0e8a16", "Signal processing"],
    ["pedal", "#c5def5"],
    ["timing", "#fbca04", "Clocks, delays and drift"],
  ]);
  addLabels(shaders, [
    ["colour", "#f9d0c4", "Colour spaces, banding and grading"],
    ["fog", "#bfd4f2"],
    ["lighting", "#fef2c0", "Sun, sky and lamps"],
    ["low-priority", "#ededed"],
    ["reflections", "#006b75"],
    ["safety", "#b60205", "Text from others must never run"],
    ["temporal", "#000000", "Differences between frames"],
    ["water", "#0052cc"],
  ]);

  // Closed, and the agent has read the approval.
  at(380);
  const metronome = store.createIssue({ project_id: piano, title: "Metronome drifts after ten minutes", labels: ["timing"] }).id;
  at(379);
  const m = store.postReview(metronome, "The clock now counts samples, so it can't drift.", [], [], "codex");
  at(378);
  store.postVerdict(metronome, { review_id: m.id, verdict: "green", body: "" });
  at(377);
  store.agentReply(metronome, "Thanks, merged.", undefined, "codex");

  // Closed by an approval that the agent hasn't read yet.
  at(120);
  const fog = store.createIssue({ project_id: shaders, title: "Fog hides the horizon", labels: ["fog"], repo_ref: "fix/fog" });
  at(100);
  const f = store.postReview(fog.id, "Fog now thins out with height.", landscape("horizon"), [], "claude");
  at(90);
  store.postVerdict(fog.id, { review_id: f.id, verdict: "green", body: "Much better. The hills read clearly now." });

  // In progress after an approval with follow-ups.
  at(80);
  const pedal = store.createIssue({ project_id: piano, title: "Sustain pedal releases too early", labels: ["pedal", "audio"] }).id;
  at(70);
  const p = store.postReview(pedal, "Notes now ring until the pedal is fully up.", strikes("pedal down"), [], "claude");
  at(60);
  store.postVerdict(pedal, {
    review_id: p.id,
    verdict: "amber",
    body: "Good enough to keep. Please open a follow-up for half-pedalling.",
  });

  // In progress, and the agent has started.
  at(50);
  const banding = store.createIssue({
    project_id: shaders,
    title: "Colour banding in dark gradients",
    labels: ["colour"],
    body: "Visible on the night sky. See the attached picture.",
  }).id;
  store.addAttachment(banding, { filename: "banding.png", data: pngs.before });
  at(49);
  const note = store.addComment(banding, { body: "It's worst near the horizon." });
  at(48.5);
  store.editComment(note.id, { body: `It's worst near the horizon, where #${fog.number} changed the fog.` });
  at(20);
  store.agentReply(banding, "Starting on this now. I'll try dithering first.", "in_progress", "codex");

  // Open, created by an agent, with a long title. The user keeps it.
  at(40);
  const water = store.createIssue(
    {
      project_id: shaders,
      title:
        "Water reflections flicker when the camera turns quickly near the shoreline and the sun is low, but only at half resolution with temporal smoothing turned on",
      labels: ["water", "reflections", "temporal", "low-priority"],
      repo_ref: "feature/water-reflections-with-a-long-branch-name",
      body: `Found while testing the fog change in #${fog.number}.`,
    },
    "agent",
    "claude",
  ).id;
  at(39);
  store.updateIssue(water, { assignee: "human", labels: ["water", "reflections", "low-priority", "bug"] });

  // Open, with unsafe Markdown. None of it should run.
  at(30);
  const markdown = store.createIssue({
    project_id: shaders,
    title: "Check how <b>unsafe</b> Markdown is shown",
    labels: ["safety"],
  }).id;
  at(29);
  store.agentReply(
    markdown,
    [
      "## Formatting",
      "",
      "Some **bold** text, `inline code` and a [link](https://example.com).",
      "",
      "- one",
      "- two",
      "",
      "```glsl",
      "vec3 colour = mix(a, b, 0.5);",
      "```",
      "",
      "| Pass | Time |",
      "| :--- | ---: |",
      "| Fog | 0.4 ms |",
      "",
      "Everything below must be harmless:",
      "",
      "<script>window.__unsafe = 'script'</script>",
      "",
      `<img src="x" onerror="window.__unsafe = 'onerror'">`,
      "",
      "[bad link](javascript:window.__unsafe='link')",
    ].join("\n"),
    undefined,
    "claude",
  );

  // Open, created by the user, not started.
  at(10);
  store.createIssue({
    project_id: piano,
    title: "Low notes sound thin on small speakers",
    assignee: "",
    labels: ["audio", "bass"],
    body: "Anything below C2 almost disappears on the laptop.",
  });

  // In review: one image set and no checklist.
  at(9);
  const light = store.createIssue({ project_id: shaders, title: "Warmer evening light", labels: ["lighting"], repo_ref: "feat/evening" }).id;
  at(5);
  store.postReview(light, "The sun sits lower and the sky is warmer. I also added the tower.", landscape(), [], "codex");

  // In review for the second time: two sets, a checklist, a single file and a past red verdict.
  at(48);
  const echo = store.createIssue({
    project_id: piano,
    title: "Give the piano an echo",
    labels: ["audio", "dsp"],
    repo_ref: "feat/echo",
    body: "C4 dies away too quickly compared with a real piano.",
  }).id;
  at(47);
  store.updateIssue(echo, { title: "Give the piano a natural echo" });
  at(26);
  const first = store.postReview(
    echo,
    "First try at a longer decay.",
    strikes(),
    [{ text: "C4 lives on after the stroke like the real piano", sets: ["strikes C4"] }],
    "claude",
  );
  at(24);
  const issue = store.getIssue(echo);
  const newId = versionId(issue, "new");
  const pianoId = versionId(issue, "real piano");
  store.postVerdict(echo, {
    review_id: first.id,
    verdict: "red",
    body: [
      `[${newId}@0:00.7] The second note starts too softly.`,
      `[${newId}@0:02.1-0:03.5] The knock and the tone feel separate. Compare [${pianoId}@0:02.1].`,
    ].join("\n\n"),
    items: [{ id: first.checklist[0].id, mark: "fail", note: "Longer, but still fades too soon" }],
  });
  at(23);
  store.agentReply(echo, "Understood. I'll join the knock and the tone.", undefined, "claude");
  at(1);
  store.postReview(
    echo,
    "The strings now swing against each other, and the knock is part of the tone.\n\nThe picture shows the new light on the **stage view**.",
    [...strikes(), ...landscape("stage view"), { filename: "nocturne.mid", data: makeMidi() }],
    [
      { text: "C4 lives on after the stroke like the real piano", sets: ["strikes C4"] },
      { text: "Knock and tone are one sound", sets: ["strikes C4"] },
      { text: "The stage looks warmer without losing detail", sets: ["stage view"] },
    ],
    "claude",
  );

  store.now = () => new Date();
  return store;
}
