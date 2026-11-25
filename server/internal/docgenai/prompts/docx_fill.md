Fill in one section of the document "%s" (type %s). Call exactly one tool, doc_fill, with fields
matching that type (as in docgen.Block): level+text (heading, level 1-3), text (paragraph), items (bullet_list/
numbered_list), items+checked (checklist, checked — booleans of the same length, optional), table {header,rows}
(table, rows — [][]string, every row the same length as header). Don't send extra fields. %s%s