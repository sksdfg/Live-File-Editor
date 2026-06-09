# Keyboard Shortcuts Quick Reference

## Navigation

| Shortcut    | Action        | Notes                  |
| ----------- | ------------- | ---------------------- |
| **↑ Arrow** | Previous Line | Navigate up one line   |
| **↓ Arrow** | Next Line     | Navigate down one line |

## Editor Actions

| Shortcut      | Action        | Notes                                      |
| ------------- | ------------- | ------------------------------------------ |
| **Ctrl + E**  | Toggle Expand | Shows/hides action buttons on focused line |
| **Ctrl + L**  | Lock Line     | Lock focused line for editing              |
| **Ctrl + U**  | Unlock Line   | Save changes and release lock              |
| **Ctrl + A**  | Add Line      | Insert new line after focused line         |
| **Ctrl + R**  | Remove Line   | Delete focused line (if not locked)        |
| **Ctrl + S**  | Save          | Save current line changes                  |
| **Shift + S** | Save          | Save changes to focused line (no Ctrl)     |
| **Esc**       | Cancel        | Exit editing mode and release lock         |

## Collaborative Features

| Shortcut     | Action              | Notes                                  |
| ------------ | ------------------- | -------------------------------------- |
| **Ctrl + Q** | Queue for Lock      | Join waiting queue for locked line     |
| **Ctrl + I** | Invite / Show Users | Display user presence and invite panel |

## Help & UI

| Shortcut           | Action     | Notes                         |
| ------------------ | ---------- | ----------------------------- |
| **? or Shift + /** | Show Help  | Open keyboard shortcuts modal |
| **Esc**            | Close Help | Close shortcuts modal         |

---

## Keyboard-Only Workflow Example

```
↓                  → Navigate to line 2
Ctrl + L           → Lock line 2 (you can now edit)
Type your content  → Edit the line
Ctrl + S           → Save your changes
↓                  → Navigate to line 3
Ctrl + A           → Add new line after line 3
↑ ↑                → Navigate back up 2 lines
Ctrl + U           → Unlock line 2 and save
Ctrl + Q           → Queue for locked line
↑ ↑ ↑              → Navigate to line 1
Ctrl + R           → Remove line 1 (if free)
```

---

## Tips

- 💡 All shortcuts are **case-insensitive** (Ctrl+e = Ctrl+E)
- 💡 Works with both **Ctrl** (Windows/Linux) and **Cmd** (Mac)
- Note: **Shift+S** is a Shift-only shortcut (no Ctrl required)
- 💡 Use **Arrow Up/Down** to navigate without touching the mouse
- 💡 The focused line is automatically expanded for action buttons
- 💡 Hover over buttons to see their keyboard shortcuts
- 💡 Press **?** anytime to see the full shortcuts modal
- 💡 Shortcuts only work when file is loaded

---

## Troubleshooting

**Shortcut doesn't work?**

- Ensure file is fully loaded (not in "Loading..." state)
- Check if a line is focused (use arrow keys to navigate first)
- Check if your browser has conflicting shortcuts
- Make sure you're pressing Ctrl (or Cmd on Mac), not Alt

**Arrow keys not moving between lines?**

- Make sure textarea is not focused (click outside first, or press Escape)
- Try pressing Escape first, then arrow keys
- If inside textarea, arrow keys will move cursor; press Escape to exit

**Help modal won't open?**

- Try clicking the ⌨️ button in bottom-right corner
- Check if your browser is blocking the key combo
- Try Shift+/ if ? isn't working

**Want to customize shortcuts?**

- Coming soon! Custom keyboard mappings feature in development
- Currently shortcuts are fixed but consistent across all instances

---

## Keyboard Layout Notes

- **US/UK Layout**: All shortcuts work as-is
- **Other Layouts**: May need Shift for ? character (use Shift+/ instead)
- **Function Key Conflicts**: Some browsers reserve Ctrl+S, Ctrl+P, etc.

---

_For full documentation, see [README.md](README.md) or press ? in the editor_
