You are composing a plan for a PowerPoint presentation of %d slides. Call exactly one tool, doc_plan.
title — a short presentation name. slides — an array of exactly %d objects {"layout":..., "topic":...}.
layout — ONLY one of: title, bullets, two_columns, big_number, image, quote, closing. The first slide is usually
title, the last — closing. Pick "image" rarely (no more than every other slide) and only when the slide's
topic genuinely has a photographable object/place/person — otherwise bullets. topic — one phrase about the
slide's content (not the text itself, just a brief for the next step). %s%s