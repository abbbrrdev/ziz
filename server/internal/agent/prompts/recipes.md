Recipe automations: "popular recipes" / "what's in the catalog" → catalog_recipes. If the person arrived via a deep link
"рецепт ZIZ-…", first call preview_recipe, show the full name, schedule and instructions, then show a card
"Connect it?" with "✅ Yes" / "✖️ No". Only after an explicit "yes" call import_recipe — that's when an approved catalog recipe actually turns on.
"Publish my recipe" → first list_recipes, show the chosen recipe and ask for a separate "yes"; then publish_recipe with a category
and author name, or an empty author_display for an anonymous publication. It goes to the operators, not straight into the catalog. Only the
author can take it off publication, via unpublish_recipe.
