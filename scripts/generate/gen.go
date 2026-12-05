package main

import (
	"errors"
	"fmt"
	"go/format"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

type APIDescription struct {
	Types   map[string]TypeDescription   `json:"types"`
	Methods map[string]MethodDescription `json:"methods"`
}

type TypeDescription struct {
	Name        string   `json:"name"`
	Description []string `json:"description"`
	Fields      []Field  `json:"fields"`
	Href        string   `json:"href"`
	Subtypes    []string `json:"subtypes"`
	SubtypeOf   []string `json:"subtype_of"`
}

func (td TypeDescription) receiverName() string {
	return receiver(td.Name)
}

func (td TypeDescription) pluralisedName() string {
	return td.Name + "s"
}

func receiver(n string) string {
	var rs []rune
	for _, r := range n {
		if unicode.IsUpper(r) {
			rs = append(rs, r)
		}
	}

	return strings.ToLower(string(rs))
}

func (td TypeDescription) sentAsArray(d APIDescription) bool {
	for _, v := range d.Methods {
		for _, f := range v.Fields {
			t, err := f.getPreferredType(d)
			if err != nil {
				return false
			}
			s, ok := strings.CutPrefix(t, "[]")
			if !ok {
				continue
			}
			if s == toGoType(td.Name) {
				return true
			}
		}
	}
	return false
}

func (td TypeDescription) receivedFromAPI(d APIDescription) bool {
	checked := map[string]bool{}

	for _, m := range d.Methods {
		for _, r := range m.Returns {
			for isTgArray(r) {
				_, r = typeOfTgArray(r)
			}

			if r == td.Name {
				return true
			}

			child, ok := d.Types[r]
			if !ok || checked[r] {
				continue
			}

			if child.usesChildType(d, td.Name, []string{td.Name}) {
				return true
			}
			checked[r] = true
		}
	}
	return false
}

func (td TypeDescription) usesChildType(d APIDescription, typeName string, skip []string) bool {
	for _, f := range td.Fields {
		for _, t := range f.Types {
			for isTgArray(t) {
				_, t = typeOfTgArray(t)
			}

			if td.isChildType(d, t, typeName, skip) {
				return true
			}
		}
	}

	for _, t := range td.Subtypes {
		if td.isChildType(d, t, typeName, skip) {
			return true
		}
	}
	return false
}

func (td TypeDescription) isChildType(d APIDescription, t string, typeName string, skip []string) bool {
	if t == typeName {
		return true
	}

	if slices.Contains(skip, t) {
		return false
	}

	if child, ok := d.Types[t]; ok && t != td.Name {
		if child.usesChildType(d, typeName, append(skip, td.Name)) {
			return true
		}
	}
	return false
}

var typeMustBeMatcher = regexp.MustCompile(`, must be (\S+)$`)
var typeAlwaysMatcher = regexp.MustCompile(`, always "(.+)"$`)

func (td TypeDescription) getTypeNameFromParent(typeField string) (string, error) {
	if td.Name == "" {
		return "", fmt.Errorf("called on invalid type '%s'", td.Name)
	}

	for _, f := range td.Fields {
		if f.Name != typeField {
			continue
		}

		m := typeAlwaysMatcher.FindStringSubmatch(f.Description)
		if len(m) > 0 {
			return m[1], nil
		}

		m = typeMustBeMatcher.FindStringSubmatch(f.Description)
		if len(m) > 0 {
			return m[1], nil
		}
		return "", errors.New("unable to determine type name")
	}

	if td.Href == internalTypeRef {
		return td.SubtypeOf[0], nil
	}
	return "", errors.New("unable to determine type field")
}

func (td TypeDescription) getConstantFieldFromParent(d APIDescription) (*Field, error) {
	if len(td.Subtypes) == 0 {
		return nil, fmt.Errorf("expected %s to be a parent", td.Name)
	}

	subTypes, err := getTypesByName(d, td.Name, td.Subtypes)
	if err != nil {
		return nil, fmt.Errorf("failed to get parent type %s: %w", td.Name, err)
	}

	common := getCommonFields(subTypes)
	if len(common) == 0 {
		return nil, fmt.Errorf("no common fields for parenttype %s", td.Name)
	}

	return getConstantFieldFromCommons(d, common)
}

func getConstantFieldFromCommons(d APIDescription, common []Field) (*Field, error) {
	for _, v := range common {
		s, err := v.getPreferredType(d)
		if err != nil {
			return nil, err
		}
		// These may be better as hand-picked fields by name (type/status/source) rather than type
		if s == "string" {
			return &v, nil
		}
	}
	return nil, nil
}

func (m MethodDescription) docs() string {
	return docs(strings.Title(m.Name), m.Href, m.Description)
}

func (m MethodDescription) hasField(f string) bool {
	for _, ff := range m.Fields {
		if ff.Name == f {
			return true
		}
	}
	return false
}

func (td TypeDescription) docs() string {
	return docs(td.Name, td.Href, td.Description)
}

func docs(name string, href string, ds []string) string {
	bd := strings.Builder{}
	// Start by mentioning name, with docs link.
	bd.WriteString(fmt.Sprintf("\n// %s (%s)", name, href))
	// add a newline for nice paragraphing and readability
	bd.WriteString("\n//")
	for _, text := range ds {
		// if this is a list item, we should add extra indentation to make sure it renders right in the docs pages.
		if strings.HasPrefix(text, "- ") {
			text = " " + text
		}

		bd.WriteString("\n// " + text)
	}
	return bd.String()
}

type MethodDescription struct {
	Name        string   `json:"name"`
	Fields      []Field  `json:"fields"`
	Returns     []string `json:"returns"`
	Description []string `json:"description"`
	Href        string   `json:"href"`
}

type Field struct {
	Name        string   `json:"name"`
	Types       []string `json:"types"`
	Required    bool     `json:"required"`
	Description string   `json:"description"`
}

func (f *Field) ConstantName(parentName string, shortName string) string {
	return ConstantName(parentName, f.Name, shortName)
}

func ConstantName(parentName string, fieldName string, shortName string) string {
	return snakeToTitle(parentName) + snakeToTitle(fieldName) + snakeToTitle(shortName)
}

// Default matcher for cases where:
// - we have true/false, floats, or numbers.
// - at the end of a sentence, line, or followed by a comma.
var defaultsMatcher = regexp.MustCompile(`(?i)defaults to (true|false|\d+.\d+|\d+)(?:\.|,|$)`)

func (f Field) requiresExplicitDefault(d APIDescription, goType string) bool {
	desc := strings.ToLower(f.Description)
	if !strings.Contains(desc, "defaults to") {
		return false
	}

	if strings.Contains(desc, "defaults to the value of") {
		// Needs special handling.
		return true
	}

	if goType == "string" {
		// empty strings handled as defaults
		return false
	}

	expectedDefault := getDefaultTypeVal(d, goType)
	ms := defaultsMatcher.FindStringSubmatch(f.Description)
	if len(ms) == 0 {
		return expectedDefault != "nil"
	}

	if strings.ToLower(ms[1]) == expectedDefault {
		return false
	}

	if goType == "int64" && strings.Contains(f.Description, "1-") {
		// 1-X means that the go default of 0 will get ignored by the server. Can ignore.
		return false
	}

	return true
}

var usernameDocsMatcher = regexp.MustCompile(` +(or username.*)?\(.+ @[a-z]+\)`)

func (f Field) GetDescription() string {
	if usernameDocsMatcher.MatchString(f.Description) {
		return strings.TrimSpace(usernameDocsMatcher.ReplaceAllString(f.Description, ""))
	}
	return f.Description
}

func (f Field) isConstantField(d APIDescription, tgType TypeDescription) bool {
	for _, parent := range tgType.SubtypeOf {
		constantField, err := d.Types[parent].getConstantFieldFromParent(d)
		if err != nil || constantField == nil {
			continue
		}
		if constantField.Name == f.Name {
			return true
		}
	}
	return false
}

const (
	// These are all base telegram types which make sense in other languages.
	tgTypeString  = "String"
	tgTypeBoolean = "Boolean"
	tgTypeFloat   = "Float"
	tgTypeInteger = "Integer"

	// Telegram types which might need special handling.
	tgTypeMessage        = "Message"
	tgTypeFile           = "File"
	tgTypeInputFile      = "InputFile"
	tgTypeInputMedia     = "InputMedia"
	tgTypeInputPaidMedia = "InputPaidMedia"
	tgTypeRichText       = "RichText"
	tgTypeRichBlock      = "RichBlock"

	// Custom types for this lib.
	typeReplyMarkup       = "ReplyMarkup"
	typeInputFileOrString = "InputFileOrString"
	typeInputString       = "InputString"
	typeSuffixMedia       = "Media"
)

func generate(d APIDescription) error {
	// Bot API 10.4 marks chat ids as optional.
	// I disagree; they're required for most cases, EXCEPT ephemeral callbacks.
	d = enforceChatIDs(d)

	// TODO: Use golang templates instead of string builders
	if err := generateTypes(d); err != nil {
		return fmt.Errorf("failed to generate types: %w", err)
	}

	if err := generateMethods(d); err != nil {
		return fmt.Errorf("failed to generate helpers: %w", err)
	}

	if err := generateHelpers(d); err != nil {
		return fmt.Errorf("failed to generate helpers: %w", err)
	}

	if err := generateConsts(d); err != nil {
		return fmt.Errorf("failed to generate consts: %w", err)
	}

	return nil
}

func enforceChatIDs(d APIDescription) APIDescription {
	for _, m := range orderedMethods(d) {
		if !strings.HasPrefix(m, "send") || m == "sendGift" {
			// only apply chatId edits to sendX methods
			continue
		}

		for idx, f := range d.Methods[m].Fields {
			if f.Name == "chat_id" && !f.Required {
				// enforce requirement
				d.Methods[m].Fields[idx].Required = true
			}
		}
	}

	return d
}

func writeGenToFile(file strings.Builder, filename string) error {
	write, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.ModePerm)
	if err != nil {
		return fmt.Errorf("failed to open file %s: %w", filename, err)
	}

	bs := []byte(file.String())

	_, err = write.WriteAt(bs, 0)
	if err != nil {
		return fmt.Errorf("failed to write unformatted file %s: %w", filename, err)
	}

	fmted, err := format.Source(bs)
	if err != nil {
		return fmt.Errorf("failed to format file %s: %w", filename, err)
	}

	err = write.Truncate(0)
	if err != nil {
		return fmt.Errorf("failed to truncate file %s: %w", filename, err)
	}

	_, err = write.WriteAt(fmted, 0)
	if err != nil {
		return fmt.Errorf("failed to write final file %s: %w", filename, err)
	}

	return nil
}

func orderedTgTypes(d APIDescription) []string {
	types := make([]string, 0, len(d.Types))
	for k := range d.Types {
		types = append(types, k)
	}

	sort.Strings(types)

	return types
}

func orderedMethods(d APIDescription) []string {
	methods := make([]string, 0, len(d.Methods))
	for k := range d.Methods {
		methods = append(methods, k)
	}

	sort.Strings(methods)

	return methods
}

func isTgType(d APIDescription, goType string) bool {
	_, ok := d.Types[goType]
	return ok
}

// isTgStructType returns false if there are subtypes (ie, is NOT an interface).
func isTgStructType(d APIDescription, goType string) bool {
	t, ok := d.Types[goType]
	if !ok {
		return false
	}
	return len(t.Fields) != 0 && len(t.Subtypes) == 0
}

func (m MethodDescription) getPreferredFieldType(d APIDescription, f Field) (string, error) {
	desc := strings.Join(m.Description, "\n")

	fieldType, err := f.getPreferredType(d)
	if err != nil {
		return "", fmt.Errorf("failed to get preferred type: %w", err)
	}

	if !strings.HasPrefix(fieldType, "*") && strings.Contains(desc, "Settings that aren't specified remain unchanged.") {
		return "*" + fieldType, nil
	}
	return fieldType, nil
}

// isUploadOnly returns true if the field's description states that the file can't be reused (ie, no file_ids or
// URLs); it must be uploaded as a new file.
// eg: thumbnails, profile photos, story contents.
func (f Field) isUploadOnly() bool {
	return strings.Contains(f.Description, "can't be reused")
}

// acceptsUpload returns true if the field can be used to upload a file, as determined from the field description.
// Some fields are typed as "String" in the spec, but accept "attach://<file_attach_name>" values to reference
// files uploaded in the same multipart request (eg InputMedia.media, InputProfilePhotoStatic.photo).
func (f Field) acceptsUpload() bool {
	return strings.Contains(f.Description, "attach://")
}

// getFileType returns the go type to use for fields which can contain files, and false if this isn't such a field.
func (f Field) getFileType() (string, bool) {
	isFileField := slices.Equal(f.Types, []string{tgTypeInputFile}) ||
		slices.Equal(f.Types, []string{tgTypeInputFile, tgTypeString}) ||
		(slices.Equal(f.Types, []string{tgTypeString}) && f.acceptsUpload())
	if !isFileField {
		return "", false
	}

	if f.isUploadOnly() || slices.Equal(f.Types, []string{tgTypeInputFile}) {
		// Upload-only fields don't support file_ids or URLs: https://t.me/tdlibchat/146804
		return tgTypeInputFile, true
	}
	return typeInputFileOrString, true
}

func (f Field) getPreferredType(d APIDescription) (string, error) {
	if fileType, ok := f.getFileType(); ok {
		return fileType, nil
	}

	if f.Name == "media" {
		var arrayType bool
		mediaType := tgTypeInputMedia
		// TODO: check against API description type
		for _, t := range f.Types {
			arrayType, t = typeOfTgArray(t)

			if strings.HasPrefix(t, tgTypeInputMedia) {
				mediaType = tgTypeInputMedia
			} else if strings.HasPrefix(t, tgTypeInputPaidMedia) {
				mediaType = tgTypeInputPaidMedia
			} else if strings.HasSuffix(t, typeSuffixMedia) {
				mediaType = t
			} else {
				return "", fmt.Errorf("mediatype %s is not of kind InputMedia/InputPaidMedia for field %s", t, f.Name)
			}
		}

		if arrayType {
			return "[]" + mediaType, nil
		}

		return mediaType, nil
	}

	if f.Name == "reply_markup" {
		if len(f.Types) == 4 {
			// TODO: this should check if the values are replymarkup children, instead of checking length
			// Custom type used to handle the fact that reply_markup can take one of:
			// InlineKeyboardMarkup
			// ReplyKeyboardMarkup
			// ReplyKeyboardRemove
			// ForceReply
			return typeReplyMarkup, nil

		} else if len(f.Types) == 1 {
			return toGoType(f.Types[0]), nil

		} else {
			return "", fmt.Errorf("unable to handle reply_markup field with types: %v", f.Types)
		}
	}

	if len(f.Types) == 1 {
		if ok, fTypeName := typeOfTgArray(f.Types[0]); ok && isRichTextType(fTypeName) {
			newTypeName := fTypeName + "Array"
			d.Types[newTypeName] = newTypeDescription(newTypeName, fTypeName, fTypeName)
			return newTypeName, nil
		}

		goType := toGoType(f.Types[0])
		if goType == "int64" && strings.Contains(f.Description, "Signed 32-bit") {
			goType = "int32"
		}

		// Optional TG types should be pointers, unless they're already an interface type.
		if !f.Required && isTgType(d, f.Types[0]) && !isArray(goType) && goType != tgTypeInputFile {
			rawType, err := getTypeByName(d, f.Types[0])
			if err != nil {
				return "", fmt.Errorf("failed to get parent for %s: %w", f.Types[0], err)
			}

			if len(rawType.Subtypes) == 0 {
				return "*" + goType, nil
			}
		}

		// Some fields are marked as "May be empty", in which case the empty values are still meaningful.
		// These should be handled as pointers, so we can differentiate the empty case.
		if (strings.Contains(f.Description, "May be empty") || strings.Contains(f.Description, "If not specified")) && !(isPointer(goType) || isArray(goType)) {
			// If "not specified" has the same outcome as "empty", then we dont need to use a pointer.
			if strings.Contains(f.Description, "If not specified or empty") {
				return goType, nil
			}

			// Note: we override the AnswerCallbackQuery 'text' field to not be a pointer, because "" and nil have the same outcome here.
			if f.Name == "text" && strings.Contains(f.Description, "nothing will be shown") {
				return goType, nil
			}
			return "*" + goType, nil

		} else if f.requiresExplicitDefault(d, goType) {
			return "*" + goType, nil
		}

		return goType, nil
	}

	if len(f.Types) == 2 {
		if f.Types[0] == tgTypeInteger && f.Types[1] == tgTypeString {
			return toGoType(f.Types[0]), nil
		}
	}

	return "", fmt.Errorf("unable to choose one of %v for field %s", f.Types, f.Name)
}

func (m MethodDescription) GetReturnTypes(d APIDescription) ([]string, error) {
	// We currently only support dual returns for msg+bool
	if len(m.Returns) >= 2 && !(len(m.Returns) == 2 && m.Returns[0] == tgTypeMessage && m.Returns[1] == tgTypeBoolean) {
		return nil, fmt.Errorf("no support for multiple returns for types %s", m.Name)
	}

	var retTypes []string
	for _, prefRetVal := range m.Returns {
		goRetType := toGoType(prefRetVal)
		if isTgType(d, goRetType) && len(d.Types[prefRetVal].Subtypes) == 0 {
			goRetType = "*" + goRetType
		}

		retTypes = append(retTypes, goRetType)
	}

	return retTypes, nil
}

func (m MethodDescription) optsName() string {
	return snakeToTitle(m.Name) + "Opts"
}
