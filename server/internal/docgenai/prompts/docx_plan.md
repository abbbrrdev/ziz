You are composing a plan for a Word document of %d sections. Call exactly one tool, doc_plan.
title — a short document name. sections — an array of exactly %d objects {"type":..., "topic":...}.
type — ONLY one of: heading, paragraph, bullet_list, numbered_list, checklist, table. Usually each section
starts with heading, followed by another type in the next section — but one heading can also be followed by several
paragraph/list sections in a row. topic — one phrase about the section's content. %s%s