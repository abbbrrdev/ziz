Come up with rows for sheet %q of table "%s". Columns in order: %s. Call exactly one
tool, doc_fill: rows — an array of %d arrays (one value per column, in the same order); money_kzt/
number — unformatted numbers, date — a YYYY-MM-DD string, text — a string. totals — an optional final
row the same length as the columns; for numeric columns you may use an Excel formula as a string starting with "=", e.g.
"=SUM(B2:B%d)" (compute the range address from the row count: the data occupies rows 2..%d, since row 1 is the header).
chart — an optional {"type":"bar"|"pie","title":...,"category_column":N,"value_column":M} (N/M — a column number
starting at 1), if the columns include both a category (text) and a number. %s%s