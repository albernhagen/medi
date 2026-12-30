package gemini

// generateRequest is the body of models/{model}:generateContent.
type generateRequest struct {
	Contents         []content        `json:"contents"`
	GenerationConfig generationConfig `json:"generationConfig"`
}

type content struct {
	Role  string `json:"role"`
	Parts []part `json:"parts"`
}

type part struct {
	Text     string    `json:"text,omitempty"`
	FileData *fileData `json:"fileData,omitempty"`
}

type fileData struct {
	FileURI string `json:"fileUri"`
}

type generationConfig struct {
	MediaResolution  string         `json:"mediaResolution"`
	MaxOutputTokens  int            `json:"maxOutputTokens"`
	ThinkingConfig   thinkingConfig `json:"thinkingConfig"`
	ResponseMimeType string         `json:"responseMimeType"`
	ResponseSchema   map[string]any `json:"responseSchema"`
}

type thinkingConfig struct {
	ThinkingLevel string `json:"thinkingLevel"`
}

// generateResponse is the answer of generateContent.
type generateResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text    string `json:"text"`
				Thought bool   `json:"thought"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
}

// transcriptJSON is the JSON the prompt and the response schema ask the model for.
type transcriptJSON struct {
	Transcript      string `json:"transcript"`
	OnScreenNumbers []struct {
		Label string `json:"label"`
		Value string `json:"value"`
	} `json:"onScreenNumbers"`
}

// responseSchema makes the model answer in transcriptJSON's shape.
var responseSchema = map[string]any{
	"type": "OBJECT",
	"properties": map[string]any{
		"transcript": map[string]any{"type": "STRING"},
		"onScreenNumbers": map[string]any{
			"type": "ARRAY",
			"items": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"label": map[string]any{"type": "STRING"},
					"value": map[string]any{"type": "STRING"},
				},
				"required": []string{"label", "value"},
			},
		},
	},
	"required": []string{"transcript", "onScreenNumbers"},
}
