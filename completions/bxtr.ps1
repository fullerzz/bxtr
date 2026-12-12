Register-ArgumentCompleter -Native -CommandName bxtr -ScriptBlock {
  param($wordToComplete, $commandAst, $cursorPosition)

  # Ask for choices at the cursor, excluding an unfinished positional argument.
  $words = @()
  foreach ($element in $commandAst.CommandElements | Select-Object -Skip 1) {
    if ($element.Extent.EndOffset -gt ($cursorPosition - $wordToComplete.Length)) { break }
    if ($element.Extent.Text -eq '--') { return }
    if ($element -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
      $words += $element.Value
    } else {
      # Preserve argument positions without evaluating variables or expressions.
      $words += $element.Extent.Text
    }
  }
  if ($wordToComplete.StartsWith('-')) { $words += $wordToComplete }

  bxtr __complete @words | ForEach-Object {
    $name, $description = $_ -split ':', 2
    if ($name.StartsWith($wordToComplete, [StringComparison]::OrdinalIgnoreCase)) {
      if (!$description) { $description = $name }
      [System.Management.Automation.CompletionResult]::new($name, $name, 'ParameterValue', $description)
    }
  }
}
