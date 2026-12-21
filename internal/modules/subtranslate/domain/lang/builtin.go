package lang

// builtinLanguages is the registry's data: one entry per language or regional variant. Adding a
// source or target language means adding an entry here. Base must be the canonical key of
// BaseKey (ISO 639-1). FunctionWords are short, very frequent words used to tell whether a line
// is in this language; Marks are characters that only this language uses among the registered
// ones. (It was languages.json in the evaluation tool of PR #34; the domain keeps no file
// formats, so it is Go now.)
func builtinLanguages() []Language {
	return []Language{
		{
			Code:           "es-419",
			Base:           "es",
			Name:           "Latin American Spanish",
			ShortName:      "Spanish",
			NativeName:     "Español (Latinoamérica)",
			DefaultForBase: true,
			Aliases:        []string{"es-la", "es-us", "es-mx", "es-ar", "es-co", "es-cl", "es-pe", "es-ve", "latino", "latam"},
			TargetRules: []string{
				"Latin American neutral Spanish. Use 'ustedes', never 'vosotros'.",
				"Use 'tú' between friends, family and peers, 'usted' for strangers, elders and superiors.",
				"Neutral vocabulary (computadora, celular, carro, enojarse). No Spain-only slang (tío, vale, mola, coger in the sense of take).",
				"Spanish punctuation: opening ¿ and ¡ (¿…? ¡…!), no space before ? or !.",
				"Spanish interjections: ¿Eh?, ¿Qué?, Tsk, ¡Ah!, ¡Oye!.",
			},
			HonorificsAdapt: "señor/señora, profesor, hermano/hermana",
			Marks:           "¿¡ñ",
			FunctionWords:   []string{"de", "que", "el", "los", "las", "y", "es", "por", "con", "para", "una", "pero", "qué", "está", "eso", "esto", "yo", "tú", "del", "al", "hay", "muy", "aquí", "así", "nada", "todo", "vamos", "porque", "también", "ahora", "puedo", "estoy", "eres", "soy", "cómo", "dónde", "cuando", "algo", "bien", "creo", "sé", "tengo", "quiero", "mi", "tu", "su", "esta", "este", "ya", "más", "lo"},
		},
		{
			Code:       "es-ES",
			Base:       "es",
			Name:       "Castilian Spanish (Spain)",
			ShortName:  "Spanish",
			NativeName: "Español (España)",
			Aliases:    []string{"es-es", "castellano", "castilian"},
			TargetRules: []string{
				"Castilian Spanish from Spain. Use 'vosotros' for plural 'you'.",
				"Use 'tú' between friends, family and peers, 'usted' for strangers, elders and superiors.",
				"Spain vocabulary (ordenador, móvil, coche, vale, tío in casual speech).",
				"Spanish punctuation: opening ¿ and ¡ (¿…? ¡…!), no space before ? or !.",
				"Spanish interjections: ¿Eh?, ¿Qué?, Tsk, ¡Ah!, ¡Oye!.",
			},
			HonorificsAdapt: "señor/señora, profesor, hermano/hermana",
			Marks:           "¿¡ñ",
			FunctionWords:   []string{"de", "que", "el", "los", "las", "y", "es", "por", "con", "para", "una", "pero", "qué", "está", "eso", "esto", "yo", "tú", "del", "al", "hay", "muy", "aquí", "así", "nada", "todo", "vamos", "porque", "también", "ahora", "puedo", "estoy", "eres", "soy", "cómo", "dónde", "cuando", "algo", "bien", "creo", "sé", "tengo", "quiero", "mi", "tu", "su", "esta", "este", "ya", "más", "lo", "vosotros", "vale"},
		},
		{
			Code:           "en",
			Base:           "en",
			Name:           "English",
			NativeName:     "English",
			DefaultForBase: true,
			Aliases:        []string{"en-us", "en-gb"},
			TargetRules: []string{
				"Natural spoken English. Keep contractions where a native speaker would use them.",
			},
			HonorificsAdapt: "Mr./Ms., teacher, brother/sister",
			FunctionWords:   []string{"the", "you", "to", "and", "is", "it", "that", "of", "what", "this", "i", "in", "me", "my", "we", "are", "don't", "not", "be", "have", "was", "your", "do", "for", "on", "with", "can", "just", "so", "he", "she", "they", "i'm", "it's", "you're", "there", "here", "know", "get", "want", "right", "now", "why", "how", "where", "will", "would", "about", "all", "if", "but", "an", "a"},
		},
		{
			Code:           "fr",
			Base:           "fr",
			Name:           "French",
			NativeName:     "Français",
			DefaultForBase: true,
			Aliases:        []string{"fr-fr", "fr-ca", "fr-be", "fr-ch"},
			TargetRules: []string{
				"Natural spoken French. Use 'tu' or 'vous' according to the relationship.",
				"French punctuation: « » quotes and a space before ? ! : ;.",
			},
			SourceNotes: []string{
				"French subtitles put a space before ? ! : ; and use « » quotes: do not copy that typography; use the target language's punctuation.",
				"'tu' and 'vous' carry register (familiar vs. polite or plural): keep the same register in the translation.",
				"'ne' is often dropped in spoken French ('j'sais pas'); slang like 'mec', 'putain', 'grave' should be rendered with equivalent colloquial words.",
			},
			HonorificsAdapt: "monsieur/madame, professeur, grand frère/grande sœur",
			Marks:           "«»œç",
			FunctionWords:   []string{"le", "les", "des", "et", "est", "je", "il", "elle", "qui", "pas", "ne", "une", "ce", "ça", "du", "vous", "nous", "on", "mais", "pour", "avec", "suis", "sur", "au", "oui", "non", "moi", "toi", "c'est", "j'ai", "qu'est-ce", "tout", "bien", "fais", "faire", "peux", "veux", "sais", "vais", "dans", "comme", "aussi", "alors", "quoi", "où", "ici", "rien", "mon", "ton", "son", "cette", "être", "avoir", "t'es", "j'suis", "y", "a", "l'", "d'"},
		},
		{
			Code:           "pt-BR",
			Base:           "pt",
			Name:           "Brazilian Portuguese",
			ShortName:      "Portuguese",
			NativeName:     "Português (Brasil)",
			DefaultForBase: true,
			Aliases:        []string{"pt-br", "pt"},
			TargetRules: []string{
				"Brazilian Portuguese. Use 'você' for 'you' and 'vocês' for plural.",
			},
			HonorificsAdapt: "senhor/senhora, professor, irmão/irmã",
			Marks:           "ãõ",
			FunctionWords:   []string{"não", "você", "eu", "isso", "uma", "um", "com", "para", "mas", "está", "ele", "ela", "do", "da", "dos", "das", "no", "na", "em", "é", "o", "os", "as", "que", "de", "e", "meu", "seu", "aqui", "agora", "também", "então", "vamos", "tudo", "nada", "muito", "sim", "foi", "vai", "tem", "sou", "estou"},
		},
		{
			Code:           "it",
			Base:           "it",
			Name:           "Italian",
			NativeName:     "Italiano",
			DefaultForBase: true,
			Aliases:        []string{"it-it"},
			TargetRules: []string{
				"Natural spoken Italian. Use 'tu' or 'Lei' according to the relationship.",
			},
			HonorificsAdapt: "signore/signora, professore, fratello/sorella",
			FunctionWords:   []string{"il", "che", "non", "di", "è", "e", "la", "un", "una", "per", "sono", "mi", "ti", "ma", "cosa", "questo", "quello", "come", "perché", "anche", "io", "tu", "lui", "lei", "noi", "voi", "gli", "del", "della", "sei", "ho", "hai", "qui", "adesso", "allora", "niente", "tutto", "bene", "dove", "andiamo", "sì"},
		},
		{
			Code:           "de",
			Base:           "de",
			Name:           "German",
			NativeName:     "Deutsch",
			DefaultForBase: true,
			Aliases:        []string{"de-de", "de-at", "de-ch"},
			TargetRules: []string{
				"Natural spoken German. Use 'du' or 'Sie' according to the relationship.",
			},
			HonorificsAdapt: "Herr/Frau, Lehrer, Bruder/Schwester",
			Marks:           "äöüß",
			FunctionWords:   []string{"der", "die", "das", "und", "ist", "nicht", "ich", "du", "er", "sie", "es", "wir", "ihr", "ein", "eine", "zu", "mit", "auf", "für", "was", "wie", "wo", "warum", "hier", "jetzt", "doch", "auch", "noch", "schon", "mich", "dich", "mir", "dir", "bin", "bist", "sind", "habe", "hast", "kann", "nein", "ja", "aber", "den", "dem"},
		},
	}
}
