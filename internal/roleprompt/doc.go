// Package roleprompt writes the text a run of a role is given.
//
// ProjectPrompt writes a project's project article, the one constitution
// file the app writes itself: the pack's own project.prompt with its pack
// rules kept, its project shape and local configuration written again for
// the project, and the languages of the project's survey, the quality tools
// of each, the scope rule of a card and the fact that the tools are
// installed added.
//
// Assemble puts together the whole text of one run: an opening from the
// app, the pack's constitution, the shared articles and the pack's own with
// the project article in the place of the pack's, the role file, and the
// inbound item. Text from outside the app is put between data lines whose
// mark it cannot hold, so it reads as the work to do and never as rules.
//
// It joins a pack with the facts of a project, so it sits above
// internal/pack, internal/survey, internal/lang and internal/qualitytools,
// and none of them depends on it. Every language and every role it writes
// comes from those packages: it names none.
package roleprompt
