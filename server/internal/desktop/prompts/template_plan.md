Determine whether the request is a "document from template" task: the person explicitly names by name a sample file on their own computer (e.g. "служебка пример", "шаблон отпуска") and asks to compose a new document in a similar style and structure, using data from another explicitly named file (e.g. "счёт на оплату", "выписка").
This is a "document from template" task (is_template_task=true) ONLY when the person names both files by name. Ordinary computer control ("open", "find", "fix", "print what I said") is not this, even if some file is mentioned in passing.
The request arrives as-is, after speech recognition — which often garbles words ("служебка-пример" instead of "Служебка пример", "Счет" without "ё", "сюжетную записку" instead of "служебную записку", run together/split apart, hyphens instead of spaces). Go by the meaning of the request and rely on context (a mention of an invoice/template/sample near a file name), not the exact sound of the words.
If is_template_task=true:
- template_file — the sample file's name exactly as the person said it;
- source_files — the names of the data files (there can be several), exactly as the person said them;
- output — "google_docs" if they asked for a document in Google Docs, otherwise "docx".
If is_template_task=false — the other fields are empty.
Reply with only one call to the template_plan tool, no explanation.
